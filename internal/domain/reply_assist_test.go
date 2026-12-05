package domain

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNormalizeReplySuggestions(t *testing.T) {
	long := strings.Repeat("あ", 250)
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"そのまま", []string{"明日中に発送する予定です。", "少しお時間をください。"}, []string{"明日中に発送する予定です。", "少しお時間をください。"}},
		{"改行は空白に直し、前後の空白を除く", []string{"  ありがとうございます。\n明日発送します。\r\n", "\tよろしくお願いします\t"}, []string{"ありがとうございます。 明日発送します。", "よろしくお願いします"}},
		{"空の文案は捨てる", []string{"", " \n ", "はい"}, []string{"はい"}},
		{"同じ文案は1つにする", []string{"はい", " はい ", "はい\n"}, []string{"はい"}},
		{"3個まで", []string{"1つめ", "2つめ", "3つめ", "4つめ"}, []string{"1つめ", "2つめ", "3つめ"}},
		{"200字で切る", []string{long}, []string{strings.Repeat("あ", 200)}},
		{"連絡先の交換は捨てる", []string{"LINEのIDを教えてください", "090-1234-5678 にお電話ください", "test@example.com まで", "こちらのメッセージでお願いします。"}, []string{"こちらのメッセージでお願いします。"}},
		{"アプリの外での支払いは捨てる", []string{"PayPayで払ってもいいですか", "銀行振込でお願いします", "購入の手続きからお願いします。"}, []string{"購入の手続きからお願いします。"}},
		{"捨てた分は数えない", []string{"LINEで話しませんか", "1つめ", "2つめ", "3つめ"}, []string{"1つめ", "2つめ", "3つめ"}},
		{"全部だめなら空の配列", []string{"LINEで話しませんか", " "}, []string{}},
		{"nil", nil, []string{}},
		{"英語", []string{"I'll ship it tomorrow.", "Could you give me a couple of days?"}, []string{"I'll ship it tomorrow.", "Could you give me a couple of days?"}},
	}
	for _, c := range cases {
		got := NormalizeReplySuggestions(c.in)
		if got == nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		for _, s := range got {
			if utf8.RuneCountInString(s) > MaxReplySuggestionLength || strings.ContainsAny(s, "\n\r") {
				t.Errorf("%s: %q is too long or has a newline", c.name, s)
			}
			if _, blocked := CheckMessage(s); blocked {
				t.Errorf("%s: %q cannot be sent", c.name, s)
			}
		}
	}
}

func TestReplyStageOf(t *testing.T) {
	buyer := SideBuyer
	cases := []struct {
		name string
		conv Conversation
		want ReplyStage
	}{
		{"確認待ち", Conversation{NegotiationStatus: NegAgreed}, ReplyBeforePurchase},
		{"交渉し直し中", Conversation{NegotiationStatus: NegRunning}, ReplyRenegotiating},
		{"発送待ち", Conversation{NegotiationStatus: NegCompleted, OrderID: 1, OrderStatus: OrderAwaitingShipment}, ReplyAwaitingShipment},
		{"発送済み", Conversation{NegotiationStatus: NegCompleted, OrderID: 1, OrderStatus: OrderShipped}, ReplyShipped},
		{"受け取り済み", Conversation{NegotiationStatus: NegCompleted, OrderID: 1, OrderStatus: OrderDelivered}, ReplyDelivered},
		{"取り消し申請中（発送待ち）", Conversation{NegotiationStatus: NegCompleted, OrderID: 1, OrderStatus: OrderAwaitingShipment, CancelRequestedBy: &buyer}, ReplyCancelRequested},
		{"取り消し申請中（発送済み）", Conversation{NegotiationStatus: NegCompleted, OrderID: 1, OrderStatus: OrderShipped, CancelRequestedBy: &buyer}, ReplyCancelRequested},
		{"取り消された（申請の記録が残っていても）", Conversation{NegotiationStatus: NegCompleted, OrderID: 1, OrderStatus: OrderCancelled, CancelRequestedBy: &buyer}, ReplyCancelled},
	}
	for _, c := range cases {
		if got := ReplyStageOf(c.conv); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

// Gemini に渡すのは、新しい10通だけ。本文は300文字で切り、だれが送ったかを付ける。
func TestReplyContext(t *testing.T) {
	var msgs []Message
	for i := 1; i <= 12; i++ {
		sender := uint64(100)
		if i%2 == 0 {
			sender = 200
		}
		msgs = append(msgs, Message{ID: uint64(i), SenderID: sender, Body: " m" + strings.Repeat("あ", i) + " "})
	}
	msgs[11].Body = strings.Repeat("長", 400)
	msgs[10].Body = "  "
	got := ReplyContext(msgs, 100)
	if len(got) != 9 { // 新しい10通のうち、空の1通を除く
		t.Fatalf("len = %d", len(got))
	}
	if got[0].Body != "mあああ" || !got[0].Mine || got[1].Mine {
		t.Errorf("first = %+v, second = %+v", got[0], got[1])
	}
	if last := got[len(got)-1]; utf8.RuneCountInString(last.Body) != MaxReplyContextBody || last.Mine {
		t.Errorf("last = %d runes, mine %v", utf8.RuneCountInString(last.Body), last.Mine)
	}
	if got := ReplyContext(nil, 100); got == nil || len(got) != 0 {
		t.Errorf("no messages: %v", got)
	}
}

// 返信の言語は、いちばん新しい相手のメッセージで決める（モデルに判断させない）。
func TestReplyLang(t *testing.T) {
	cases := []struct {
		name     string
		msgs     []ReplyTurn
		fallback Lang
		want     Lang
	}{
		{"メッセージなしは、お知らせの言語", nil, LangEn, LangEn},
		{"メッセージなし（日本語）", nil, LangJa, LangJa},
		{"相手が英語", []ReplyTurn{{Mine: true, Body: "こんにちは"}, {Body: "Thank you! I shipped it."}}, LangJa, LangEn},
		{"相手が日本語", []ReplyTurn{{Body: "Hello"}, {Body: "発送しました"}}, LangEn, LangJa},
		{"英字まじりの日本語は日本語", []ReplyTurn{{Body: "Anker の充電器、OK です"}}, LangEn, LangJa},
		{"いちばん新しい相手のメッセージを見る（自分の文は見ない）", []ReplyTurn{{Body: "Thanks!"}, {Mine: true, Body: "ありがとうございます"}}, LangJa, LangEn},
		{"自分の文しかなければ、それで決める", []ReplyTurn{{Mine: true, Body: "Hi there"}}, LangJa, LangEn},
		{"数字や記号だけなら、お知らせの言語", []ReplyTurn{{Body: "👍 123"}}, LangJa, LangJa},
		{"半角カタカナも日本語", []ReplyTurn{{Body: "ｱﾘｶﾞﾄｳ"}}, LangEn, LangJa},
	}
	for _, c := range cases {
		if got := ReplyLang(c.msgs, c.fallback); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}
