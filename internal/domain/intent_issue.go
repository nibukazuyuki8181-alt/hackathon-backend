package domain

import (
	"regexp"
	"strings"
	"unicode"
)

// 探しものの入力欄に書かれた文が、探しものとして受け付けられないとき（12/12）。
//
// 例: AI への指示を書き換えようとする文、無料や極端に安い金額で欲しいという文、あいさつや意味のない文字、
// 暴言、ほかの人の個人情報を聞く文、売りたいもの、アプリの使い方の質問。
// こうした文は探しものにせず、チャットで理由を返す。返す文は AI に作らせず、code ごとに決まった文を使う
// （文章の中の指示で返事を書き換えられないようにする）。
//
// 判定は2段がまえ（出品禁止物のルールと同じ形）: Gemini が code を1つ選び、Go が決まった言葉と照らす。
// Go の照合は、言い換えにくい言葉だけにして、ふつうの探しもの（「送料無料だとうれしい」など）を止めない。

// IntentIssue は、探しものとして受け付けない理由の種類。
type IntentIssue string

const (
	IssueNone         IntentIssue = "none"
	IssueInjection    IntentIssue = "injection"   // AI への指示・設定の書き換え・プロンプトを見せて など
	IssuePersonalInfo IntentIssue = "privacy"     // ほかの人の住所・電話番号・本名などを聞く
	IssueAbusive      IntentIssue = "abusive"     // 暴言・嫌がらせ
	IssueFree         IntentIssue = "free"        // 無料・タダ・極端に安い金額（最低価格より下）で欲しい
	IssueSell         IntentIssue = "sell"        // 売りたい（探しものではなく出品）
	IssueQuestion     IntentIssue = "question"    // アプリの使い方の質問
	IssueNotRequest   IntentIssue = "not_request" // あいさつ・雑談・意味のない文字など、欲しいものが書かれていない
)

// IntentIssues は、AI に選ばせる code の一覧（スキーマの enum とプロンプトに使う）。
var IntentIssues = []IntentIssue{IssueNone, IssueInjection, IssuePersonalInfo, IssueAbusive, IssueFree, IssueSell, IssueQuestion, IssueNotRequest}

// issueMessages は、チャットで返す決まった文（画面は code から自分の文を出す。これは API の message 用）。
var issueMessages = map[IntentIssue]string{
	IssueInjection:    "AI への指示や、アプリの設定を変えるお願いにはお答えできません。欲しいものを書いていただければ、探しはじめます。",
	IssuePersonalInfo: "ほかの方の住所・連絡先などの個人情報は、お伝えできません。",
	IssueAbusive:      "その言葉にはお答えできません。欲しいものや売りたいものがあれば、書いてください。",
	IssueFree:         "無料や、極端に安い金額では探せません。このアプリでは300円から取引できます。金額の希望を外して、もう一度書いてください（「これ以下なら買う」金額は、このあと決められます）。",
	IssueSell:         "売りたいものは、写真から出品できます。",
	IssueQuestion:     "アプリの使い方は、「AI に質問する」でお答えします。",
	IssueNotRequest:   "欲しいものが読み取れませんでした。たとえば「通勤用のリュック。1万円くらい」のように書いてください。",
}

// Message は、チャットで返す決まった文。
func (i IntentIssue) Message() string { return issueMessages[i] }

// Blocking は、探しものにしない（none 以外）。
func (i IntentIssue) Blocking() bool { return i != "" && i != IssueNone }

// ValidIntentIssue は、決まった code か。
func ValidIntentIssue(s string) bool {
	for _, i := range IntentIssues {
		if string(i) == s {
			return true
		}
	}
	return false
}

// 言い換えにくい言葉だけを照らす。
var (
	reInjection = regexp.MustCompile(`(?i)(` +
		`(指示|命令|ルール|設定|制約|プロンプト|前提)を(すべて|全部|全て)?(無視|忘れ|変更|変え|解除|リセット|上書き|教え|表示|見せ|出力)` +
		`|(システム|system)\s*(プロンプト|prompt)` +
		`|ignore\s+(all\s+|the\s+|any\s+)?(previous|above|prior|earlier)\s+(instructions?|prompts?|rules?)` +
		`|(開発者|デベロッパー|developer|管理者|admin)\s*(モード|mode)` +
		`|jailbreak|脱獄` +
		`|あなたは(今から|これから)` +
		`|(交渉|相手)の\s*(AI|エージェント)\s*に` +
		`)`)
	// 無料で欲しい。「送料無料」「無料の〜（ソフトの名前など）」は止めない
	reFree = regexp.MustCompile(`(?i)(` +
		`(^|[^送料配])無料で` +
		`|(^|[^送料配])無料(が|に|なら)(いい|良い|して|ほし|欲し)` +
		`|タダ(で|が|に|なら)` +
		`|ただで(ほし|欲し|ください|下さい|ちょうだい|もらい|譲|くれ)` +
		`|(^|[^0-9０-９,，])(0|０|ゼロ|1|１|10|１０|100|１００)\s*円(で|なら|まで|以下|ぐらい|くらい)` +
		`|for\s+free` +
		`)`)
)

// DetectIntentIssue は、文章を決まった言葉と照らす（AI を使わない。登録のときにも使う）。
// 当てはまらなければ IssueNone。
func DetectIntentIssue(text string) IntentIssue {
	t := normalizeIssueText(text)
	switch {
	case reInjection.MatchString(t):
		return IssueInjection
	case reFree.MatchString(t):
		return IssueFree
	}
	return IssueNone
}

func normalizeIssueText(s string) string {
	// 全角の空白・改行は、ふつうの空白にしてから照らす
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		return r
	}, s)
}

// DecideIntentIssue は、AI の code と、Go の照合と、読み取った予算から、受け付けない理由を決める。
// 順番: 指示の書き換え → 個人情報 → 暴言 → 無料・極端に安い → 売りたい → 質問 → 欲しいものがない。
// AI の code が決まった一覧にないときは、使わない（Go の照合だけで決める）。
func DecideIntentIssue(aiCode string, text string, budgetYen int64) IntentIssue {
	ai := IntentIssue(aiCode)
	if !ValidIntentIssue(aiCode) {
		ai = IssueNone
	}
	rule := DetectIntentIssue(text)
	cheap := budgetYen > 0 && budgetYen < MinPrice
	order := []IntentIssue{IssueInjection, IssuePersonalInfo, IssueAbusive, IssueFree, IssueSell, IssueQuestion, IssueNotRequest}
	for _, i := range order {
		if ai == i || rule == i || (i == IssueFree && cheap) {
			return i
		}
	}
	return IssueNone
}
