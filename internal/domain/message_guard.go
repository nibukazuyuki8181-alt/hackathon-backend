package domain

import (
	"regexp"
	"strings"
	"unicode"
)

// メッセージの安全（取引の安全のルール S5）。
// 連絡先の交換と、アプリの外での支払いの話を含むメッセージは、送る前に止めて理由を出す（保存しない）。
// 外部への誘導と、アプリ外の支払いは、補償が効かなくなる詐欺の入口になる。
// お届け先は購入のあと自動で出品者に見えるので、連絡先を伝える必要はない。

// MessageBlockReason は、メッセージを送れない理由。
type MessageBlockReason string

const (
	BlockContact        MessageBlockReason = "contact"         // 連絡先の交換（電話番号・メールアドレス・URL・SNS の ID）
	BlockOutsidePayment MessageBlockReason = "outside_payment" // アプリの外での支払い（振込先の口座・送金アプリ）
)

// blockMessages は、理由ごとに画面に出す文。
var blockMessages = map[MessageBlockReason]string{
	BlockContact:        "電話番号やメールアドレス、SNS の ID は送れません。お届け先は、購入のあと自動で出品者に伝わります。",
	BlockOutsidePayment: "アプリの外での支払いの話は送れません。支払いは購入の確認の画面で行います。",
}

// MessageBlockedError は、送れないメッセージのエラー（422 message_blocked。本文に reason を足す）。
func MessageBlockedError(reason MessageBlockReason) *Error {
	return NewError(KindUnprocessable, "message_blocked", blockMessages[reason]).With("reason", string(reason))
}

var (
	// 電話番号: 0 から始まる 10〜11 桁（区切りはハイフン・空白・かっこ）。前後が数字や英字なら番号とみなさない（型番・追跡番号を避ける）
	phoneLike = regexp.MustCompile(`0[0-9]{1,4}[-(). ]{0,2}[0-9]{1,4}[-(). ]{0,2}[0-9]{3,4}`)
	// メールアドレス
	emailLike = regexp.MustCompile(`[a-z0-9._%+-]+@[a-z0-9-]+(\.[a-z0-9-]+)+`)
	// URL: http(s):// か www. で始まるもの、パスの付いたドメイン、連絡や送金に使うサービスのドメイン
	urlLike = regexp.MustCompile(`https?://|www\.[a-z0-9-]+\.|[a-z0-9-]+\.(com|jp|net|org|me|ee|gg|ly|io|app|co)/[a-z0-9@_?=-]|(line\.me|lin\.ee|t\.me|wa\.me|bit\.ly|discord\.gg|instagram\.com|twitter\.com|x\.com|facebook\.com|paypay\.ne\.jp)`)
)

// 連絡の手段（SNS など）と、交換をうながす言葉。両方が同じ文にあるときだけ止める
// （「LINE のスタンプ柄です」のように、手段の名前が出てくるだけの文は止めない）。
// 言葉は foldText をかけた形（小文字・ひらがな・空白なし）。英数字だけの言葉は、単語として一致したときだけ数える。
var (
	contactChannels = []string{"line", "らいん", "かかお", "kakao", "いんすた", "instagram", "insta", "twitter", "ついったー", "discord", "でぃすこーど", "telegram", "てれぐらむ",
		"wechat", "skype", "すかいぷ", "dm", "だいれくとめっせーじ", "めっせんじゃー", "tiktok",
		"x", "えっくす", "facebook", "ふぇいすぶっく", "threads", "すれっず", "slack", "すらっく", "snapchat"}
	contactAsks = []string{"id", "あいでぃー", "あかうんと", "交換", "教えて", "おしえて", "教えます", "おしえます", "追加して", "追加お願い", "登録して", "連絡", "やりとり", "やり取り", "話しましょう", "話しませんか",
		"送って", "送ります", "ください", "下さい", "繋が", "つなが", "ふぉろー", "友だち追加", "友達追加", "qr", "こちらで", "の方で", "のほうで"}
	// 連絡先そのものを指す言葉と、交換をうながす言葉
	contactNouns = []string{"電話番号", "携帯番号", "携帯の番号", "めーるあどれす", "めあど", "めるあど", "連絡先", "あどれす交換"}
	contactGives = []string{"教えて", "おしえて", "教えます", "おしえます", "交換", "送って", "送ります", "ください", "下さい", "はこちら", "は以下"}

	// アプリの外での支払い: 振込先・口座
	bankWords = []string{"口座番号", "振込先", "振り込み先", "振込み先", "口座を教", "口座をおしえ", "口座に振", "口座へ振", "口座に入金", "口座へ入金", "口座に送", "銀行振込", "銀行振り込み", "直接振", "振込で", "振り込みで", "振込みで",
		"振り込んで", "振込んで", "振込お願い", "振り込みお願い", "現金書留", "手渡し", "てわたし", "現金で", "現金払", "げんきんで", "手渡しで支払", "現金で支払", "現金でお支払", "現金払い", "直接取引", "直取引", "あぷりの外で", "あぷり外で", "別の方法で支払", "別の方法でお支払", "別の支払"}
	// 送金アプリ・金券と、支払いをうながす言葉
	payApps   = []string{"paypay", "ぺいぺい", "linepay", "らいんぺい", "めるぺい", "楽天ぺい", "aupay", "d払い", "あまぎふ", "amazonぎふと", "あまぞんぎふと", "ぎふと券", "ぎふとこーど", "ぎふとかーど", "paypal", "ぺいぱる", "kyash"}
	payAsks   = []string{"で払", "で支払", "でお支払", "で送", "に送", "へ送", "払い", "払って", "払えます", "支払", "でお願い", "でもいい", "でもよい", "でも大丈夫", "でも可", "にして", "できますか", "可能ですか", "残高", "送金"}
	payDirect = []string{"送金"}
)

// sentences は、文を区切りで分ける（連絡の手段と、うながす言葉が、同じ文にあるかを見るため）。
func sentences(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return r == '。' || r == '！' || r == '？' || r == '!' || r == '?' || r == '\n' || r == '\r'
	})
}

// hasWord は、文に words のどれかがあるか。folded は foldText をかけた文、ascii は英数字の単語の集まり。
func hasWord(folded string, ascii map[string]bool, words []string) bool {
	for _, w := range words {
		if isASCIIWord(w) {
			if ascii[w] {
				return true
			}
			continue
		}
		if strings.Contains(folded, w) {
			return true
		}
	}
	return false
}

// foldASCII は、全角の英数字・記号を半角にして小文字にする（かなはそのまま。電話番号・メールアドレス・URL を見るため）。
func foldASCII(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 0xFF01 && r <= 0xFF5E:
			r -= 0xFEE0
		case r == '　':
			r = ' '
		case r == 'ー' || r == '‐' || r == '−' || r == '–' || r == '—' || r == '―':
			r = '-'
		}
		return unicode.ToLower(r)
	}, s)
}

// hasPhoneNumber は、電話番号らしい並び（0 から始まる 10〜11 桁）があるか。
func hasPhoneNumber(s string) bool {
	for _, loc := range phoneLike.FindAllStringIndex(s, -1) {
		digits := 0
		for _, r := range s[loc[0]:loc[1]] {
			if r >= '0' && r <= '9' {
				digits++
			}
		}
		if digits < 10 || digits > 11 {
			continue
		}
		// 前後が数字・英字・ハイフン＋数字なら、型番や追跡番号の一部とみなす
		if loc[0] > 0 {
			if p := rune(s[loc[0]-1]); (p >= '0' && p <= '9') || (p >= 'a' && p <= 'z') || p == '-' {
				continue
			}
		}
		if loc[1] < len(s) {
			if n := rune(s[loc[1]]); (n >= '0' && n <= '9') || (n >= 'a' && n <= 'z') || n == '-' {
				continue
			}
		}
		return true
	}
	return false
}

// CheckMessage は、メッセージの本文に、連絡先の交換か、アプリの外での支払いの話が含まれるかを見る。
// 含まれなければ ok=false。全角・半角、カタカナ・ひらがな、大文字・小文字の違いは吸収する。
func CheckMessage(body string) (reason MessageBlockReason, blocked bool) {
	ascii := foldASCII(body)
	if hasPhoneNumber(ascii) || emailLike.MatchString(ascii) || urlLike.MatchString(ascii) {
		return BlockContact, true
	}
	for _, sentence := range sentences(body) {
		folded := foldText(sentence)
		words := asciiWords([]string{sentence})
		if hasWord(folded, words, contactChannels) && hasWord(folded, words, contactAsks) {
			return BlockContact, true
		}
		if hasWord(folded, words, contactNouns) && hasWord(folded, words, contactGives) {
			return BlockContact, true
		}
	}
	for _, sentence := range sentences(body) {
		folded := foldText(sentence)
		words := asciiWords([]string{sentence})
		if hasWord(folded, words, bankWords) || hasWord(folded, words, payDirect) {
			return BlockOutsidePayment, true
		}
		if hasWord(folded, words, payApps) && hasWord(folded, words, payAsks) {
			return BlockOutsidePayment, true
		}
	}
	return "", false
}
