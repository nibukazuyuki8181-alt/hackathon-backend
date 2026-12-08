package usecase

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

type fakeSuggester struct {
	raw   []string
	err   error
	got   domain.ReplyInput
	calls int
}

func (f *fakeSuggester) SuggestReplies(_ context.Context, in domain.ReplyInput) ([]string, error) {
	f.got = in
	f.calls++
	return f.raw, f.err
}

type replyConvs struct {
	domain.ConversationRepository
	conv domain.Conversation
	msgs []domain.Message
	sent int
}

func (m *replyConvs) Find(_ context.Context, id uint64) (domain.Conversation, error) {
	if id != m.conv.ID {
		return domain.Conversation{}, domain.ErrNotFound
	}
	return m.conv, nil
}
func (m *replyConvs) RecentMessages(_ context.Context, _ uint64, limit int) ([]domain.Message, error) {
	if len(m.msgs) > limit {
		return m.msgs[len(m.msgs)-limit:], nil
	}
	return m.msgs, nil
}
func (m *replyConvs) Send(_ context.Context, msg domain.Message) (domain.Message, error) {
	m.sent++
	return msg, nil
}

func TestReplySuggest(t *testing.T) {
	now := time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC)
	deadline := now.Add(7 * 24 * time.Hour)
	price := uint32(5700)
	buyerSide := domain.SideBuyer
	seller, buyer, other := domain.User{ID: 200}, domain.User{ID: 100, NotifyLang: domain.LangEn}, domain.User{ID: 300}
	ordered := domain.Conversation{ID: 3, BuyerID: 100, SellerID: 200, NegotiationStatus: domain.NegCompleted, OrderID: 9, OrderStatus: domain.OrderAwaitingShipment,
		ItemName: "Anker 充電器", Price: &price, ShipDeadline: &deadline}
	// 購入の前の会話は、購入者が1通送ってから出品者に見える（12/8）
	question := &domain.Message{ID: 1, SenderID: 100, Body: "箱はありますか？"}
	agreed := domain.Conversation{ID: 3, BuyerID: 100, SellerID: 200, NegotiationStatus: domain.NegAgreed, ItemName: "Anker 充電器", Price: &price, Last: question}
	closed := domain.Conversation{ID: 3, BuyerID: 100, SellerID: 200, NegotiationStatus: domain.NegDeclined, ItemName: "Anker 充電器", Last: question}
	cancelling := ordered
	cancelling.CancelRequestedBy = &buyerSide
	asked := []domain.Message{{ID: 1, SenderID: 100, Body: "発送はいつごろですか？"}}

	cases := []struct {
		name      string
		user      domain.User
		id        uint64
		conv      domain.Conversation
		msgs      []domain.Message
		raw       []string
		aiErr     error
		want      []string
		wantCode  string
		wantKind  domain.ErrorKind
		wantCalls int
		check     func(t *testing.T, in domain.ReplyInput)
	}{
		{name: "出品者が、購入者の質問に答える", user: seller, id: 3, conv: ordered, msgs: asked,
			raw:  []string{"明日中に発送する予定です。", "2〜3日お時間をください。\n準備ができたらご連絡します。", "お届け先に変更はありませんか？"},
			want: []string{"明日中に発送する予定です。", "2〜3日お時間をください。 準備ができたらご連絡します。", "お届け先に変更はありませんか？"}, wantCalls: 1,
			check: func(t *testing.T, in domain.ReplyInput) {
				if in.Role != domain.SideSeller || in.Stage != domain.ReplyAwaitingShipment || in.ItemName != "Anker 充電器" || in.Price == nil || *in.Price != 5700 ||
					in.ShipDeadline == nil || !in.ShipDeadline.Equal(deadline) || !in.Now.Equal(now) || in.Lang != domain.LangJa || in.CancelRequestedBy != nil {
					t.Errorf("input = %+v", in)
				}
				if !reflect.DeepEqual(in.Messages, []domain.ReplyTurn{{Mine: false, Body: "発送はいつごろですか？"}}) {
					t.Errorf("messages = %+v", in.Messages)
				}
			}},
		{name: "購入者の立場で、メッセージが0通（最初のあいさつ）", user: buyer, id: 3, conv: agreed,
			raw: []string{"Hello! I'm looking forward to this.", "Hi, thank you."}, want: []string{"Hello! I'm looking forward to this.", "Hi, thank you."}, wantCalls: 1,
			check: func(t *testing.T, in domain.ReplyInput) {
				if in.Role != domain.SideBuyer || in.Stage != domain.ReplyBeforePurchase || len(in.Messages) != 0 || in.Messages == nil || in.ShipDeadline != nil || in.Lang != domain.LangEn {
					t.Errorf("input = %+v", in)
				}
			}},
		{name: "購入の前は、購入者にはまとまった金額を渡す", user: buyer, id: 3, conv: agreed, raw: []string{"Thank you."}, want: []string{"Thank you."}, wantCalls: 1,
			check: func(t *testing.T, in domain.ReplyInput) {
				if in.Price == nil || *in.Price != 5700 {
					t.Errorf("the buyer's own agreed price should be given: %+v", in)
				}
			}},
		{name: "購入の前は、出品者にはまとまった金額を渡さない（売れるまで、出品者は金額を知らない）", user: seller, id: 3, conv: agreed,
			raw: []string{"ご質問があればどうぞ。"}, want: []string{"ご質問があればどうぞ。"}, wantCalls: 1,
			check: func(t *testing.T, in domain.ReplyInput) {
				if in.Role != domain.SideSeller || in.Stage != domain.ReplyBeforePurchase || in.Price != nil {
					t.Errorf("the seller must not be given the agreed price before the purchase: %+v", in)
				}
			}},
		{name: "取り消しの申請中は、だれが申請したかを渡す（発送の期限は渡さない）", user: seller, id: 3, conv: cancelling, msgs: asked, raw: []string{"承知しました。", "確認します。"},
			want: []string{"承知しました。", "確認します。"}, wantCalls: 1,
			check: func(t *testing.T, in domain.ReplyInput) {
				if in.Stage != domain.ReplyCancelRequested || in.CancelRequestedBy == nil || *in.CancelRequestedBy != domain.SideBuyer || in.ShipDeadline != nil {
					t.Errorf("input = %+v", in)
				}
			}},
		{name: "送れない文案は捨てる", user: seller, id: 3, conv: ordered, msgs: []domain.Message{{ID: 1, SenderID: 100, Body: "LINEで話しませんか"}},
			raw:  []string{"いいですね、LINEのIDを教えてください。", "すみませんが、こちらのメッセージでお願いします。", "すみませんが、こちらのメッセージでお願いします。"},
			want: []string{"すみませんが、こちらのメッセージでお願いします。"}, wantCalls: 1},
		{name: "文案が1つも残らなければ失敗", user: seller, id: 3, conv: ordered, raw: []string{"LINEのIDを教えてください", " "}, wantCode: "suggest_failed", wantKind: domain.KindUnavailable, wantCalls: 1},
		{name: "文案が空なら失敗", user: seller, id: 3, conv: ordered, raw: nil, wantCode: "suggest_failed", wantKind: domain.KindUnavailable, wantCalls: 1},
		{name: "Gemini の混雑", user: seller, id: 3, conv: ordered, aiErr: domain.ErrAIBusy, wantCode: "suggest_failed", wantKind: domain.KindUnavailable, wantCalls: 1},
		{name: "Gemini の設定の誤り", user: seller, id: 3, conv: ordered, aiErr: domain.ErrAIConfig, wantCode: "suggest_failed", wantKind: domain.KindUnavailable, wantCalls: 1},
		{name: "当事者でない人には見つからない", user: other, id: 3, conv: ordered, wantCode: "not_found", wantKind: domain.KindNotFound},
		{name: "ない会話", user: seller, id: 4, conv: ordered, wantCode: "not_found", wantKind: domain.KindNotFound},
		{name: "終わった会話は、送信と同じエラー", user: seller, id: 3, conv: closed, wantCode: "conversation_closed", wantKind: domain.KindConflict},
	}
	for _, c := range cases {
		ai := &fakeSuggester{raw: c.raw, err: c.aiErr}
		convs := &replyConvs{conv: c.conv, msgs: c.msgs}
		usage := &memUsage{}
		uc := NewReplyUsecase(convs, ai).WithDailyLimit(usage, 5, func() time.Time { return now })
		got, err := uc.Suggest(context.Background(), c.user, c.id)
		if codeOf(err) != c.wantCode || kindOf(err) != c.wantKind || (err == nil) != (c.wantCode == "") {
			t.Errorf("%s: err = %v, want code %q", c.name, err, c.wantCode)
			continue
		}
		if err == nil && !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		if ai.calls != c.wantCalls {
			t.Errorf("%s: Gemini calls = %d, want %d", c.name, ai.calls, c.wantCalls)
		}
		// 回数は、Gemini を呼ぶ依頼だけを1回ずつ数える（権限・終了のエラーは数えない）
		if n := usage.counts[string(domain.UsageReplySuggest)+"/2026-12-05/"+string(rune('0'+c.user.ID))]; n != c.wantCalls {
			t.Errorf("%s: counted %d, want %d", c.name, n, c.wantCalls)
		}
		if convs.sent != 0 {
			t.Errorf("%s: a suggestion must never be sent automatically", c.name)
		}
		if c.check != nil && err == nil {
			c.check(t, ai.got)
		}
	}
}

// 返信アシストには、1人あたりの1日の上限がある（ほかの AI の口とは別に数える。日付が変わると戻る）。
func TestReplySuggest_DailyLimit(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 5, 23, 0, 0, 0, time.UTC)
	usage := &memUsage{}
	ai := &fakeSuggester{raw: []string{"はい", "いいえ"}}
	convs := &replyConvs{conv: domain.Conversation{ID: 3, BuyerID: 1, SellerID: 2, NegotiationStatus: domain.NegAgreed, Last: &domain.Message{ID: 1, SenderID: 1}}}
	uc := NewReplyUsecase(convs, ai).WithDailyLimit(usage, 2, func() time.Time { return now })
	alice, bob := domain.User{ID: 1}, domain.User{ID: 2}

	// ほかの種類の回数は、この枠に数えない
	for i := 0; i < 5; i++ {
		_, _ = usage.Increment(ctx, alice.ID, domain.UsageHelpAsk, domain.UsageDay(now))
		_, _ = usage.Increment(ctx, alice.ID, domain.UsageTranscribeVoice, domain.UsageDay(now))
	}
	for i := 0; i < 2; i++ {
		if _, err := uc.Suggest(ctx, alice, 3); err != nil {
			t.Fatalf("suggest %d: %v", i+1, err)
		}
	}
	_, err := uc.Suggest(ctx, alice, 3)
	if codeOf(err) != "ai_daily_limit" || kindOf(err) != domain.KindTooManyRequests || err != domain.ErrReplyDailyLimit {
		t.Fatalf("third suggest: %v", err)
	}
	if ai.calls != 2 {
		t.Errorf("Gemini must not be called over the limit: %d calls", ai.calls)
	}
	// ほかの人は使える。日付が変わると戻る
	if _, err := uc.Suggest(ctx, bob, 3); err != nil {
		t.Errorf("bob: %v", err)
	}
	now = now.Add(2 * time.Hour)
	if _, err := uc.Suggest(ctx, alice, 3); err != nil {
		t.Errorf("next day: %v", err)
	}
	// 上限なし（0）なら数えない
	free := NewReplyUsecase(convs, ai).WithDailyLimit(usage, 0, func() time.Time { return now })
	for i := 0; i < 5; i++ {
		if _, err := free.Suggest(ctx, alice, 3); err != nil {
			t.Fatalf("no limit: %v", err)
		}
	}
}
