package domain

import "testing"

func TestCheckMessage(t *testing.T) {
	blocked := map[MessageBlockReason][]string{
		BlockContact: {
			"090-1234-5678 に電話ください",
			"番号は０９０１２３４５６７８です",
			"03 1234 5678 までお願いします",
			"taro.yamada@example.com に送ってください",
			"ｔａｒｏ＠ｅｘａｍｐｌｅ．ｃｏｍ",
			"https://example.com/abc を見てください",
			"line.me/ti/p/abcdef から追加できます",
			"LINEのIDを教えてください",
			"ラインで連絡しませんか",
			"LINE交換しましょう",
			"インスタのDMでやりとりしたいです",
			"カカオのIDは taro123 です",
			"DMください",
			"電話番号を教えてください",
			"メールアドレスを交換しましょう",
			"連絡先はこちらです",
			"Xでフォローしてください",
			"フェイスブックで連絡しませんか",
		},
		BlockOutsidePayment: {
			"振込先を教えます",
			"口座番号は 1234567 です",
			"銀行振込でもいいですか",
			"直接振り込みます",
			"PayPayで払ってもいいですか",
			"現金手渡しでどうですか",
			"手渡しでお願いできますか",
			"ペイペイで送ります",
			"Amazonギフト券でお願いできますか",
			"直接取引にしませんか",
			"アプリの外で支払います",
			"現金書留で送ります",
			"送金します",
		},
	}
	for want, texts := range blocked {
		for _, text := range texts {
			if got, ok := CheckMessage(text); !ok || got != want {
				t.Errorf("%q: got %q %v, want %q", text, got, ok, want)
			}
		}
	}
	// 普通の文は巻き込まない
	for _, text := range []string{
		"LINE のスタンプ柄です",
		"型番は 090-A です",
		"よろしくお願いします。明日発送します。",
		"サイズは 27cm、重さは 350g です",
		"追跡番号は 1234-5678-9012 です",
		"お問い合わせ番号 0123456789012 で追跡できます",
		"2026-12-10 に届く予定です",
		"メール便で送ってください",
		"PayPayフリマでも出品していました",
		"Amazon.co.jp で2020年に買いました",
		"銀行の近くのコンビニから発送します",
		"ラインストーンが1つ取れています",
		"インスタ映えする色です",
		"付属品は箱と説明書です。ご確認ください。",
		"dmm のロゴが入っています",
		"admin 用のキーも付いています",
		"口コミの評判が良かったので買いました",
		"届いたら受け取りの確認をお願いします",
		"ID カードホルダーとしても使えます",
		"電話番号の登録は不要な機種です",
		"コンビニ払いで購入しました",
		"",
	} {
		if got, ok := CheckMessage(text); ok {
			t.Errorf("%q must not be blocked (got %q)", text, got)
		}
	}
}

func TestMessageBlockedError(t *testing.T) {
	e := MessageBlockedError(BlockOutsidePayment)
	if e.Kind != KindUnprocessable || e.Code != "message_blocked" || e.Fields["reason"] != "outside_payment" || e.Message == "" {
		t.Errorf("error = %+v", e)
	}
	if MessageBlockedError(BlockContact).Message == e.Message {
		t.Error("each reason has its own message")
	}
}
