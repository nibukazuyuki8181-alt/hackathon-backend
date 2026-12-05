package domain

import (
	"context"
	"strings"
	"unicode/utf8"
)

// 使い方を AI に聞く（POST /help/ask）。アプリの使い方と決まりをまとめた文書だけを根拠に答える。
// 質問も答えも保存しない（DB にもログにも残さない）。

const (
	// MaxHelpQuestionLength は、質問の最大の文字数（前後の空白を除いたあと）。
	MaxHelpQuestionLength = 300
	// MaxHelpHistory は、Gemini に渡すこれまでのやりとりの件数（超えたら新しいものだけ使う）。
	MaxHelpHistory = 6
	// MaxHelpHistoryText は、これまでのやりとりの1件の最大の文字数（超えた分は切る）。
	MaxHelpHistoryText = 600
	// MaxHelpAnswerLength は、答えの最大の文字数（超えた分は切る）。
	MaxHelpAnswerLength = 800
	// MaxHelpLinks は、答えに付ける案内のリンクの数の上限。
	MaxHelpLinks = 2
)

// HelpRole は、これまでのやりとりの発言者。
type HelpRole string

const (
	HelpRoleUser      HelpRole = "user"
	HelpRoleAssistant HelpRole = "assistant"
)

// HelpTurn は、これまでのやりとりの1件。
type HelpTurn struct {
	Role HelpRole
	Text string
}

// HelpInput は、Gemini に渡す質問。NormalizeHelpQuestion・NormalizeHelpHistory・NormalizeLang を通したもの。
type HelpInput struct {
	Question string
	History  []HelpTurn
	Lang     Lang
}

// HelpRaw は、Gemini の答えそのまま。NormalizeHelpAnswer を通してから返す。
type HelpRaw struct {
	Answer   string
	Known    bool
	LinkKeys []string
}

// HelpLink は、答えに付ける案内のリンク（画面のパス）。
type HelpLink struct {
	Label string
	Path  string
}

// HelpAnswer は、利用者に返す答え。
type HelpAnswer struct {
	Answer string
	Known  bool // 文書から答えられたか（false なら「分かりません」の案内）
	Links  []HelpLink
}

// HelpAnswerer は、文書をもとに使い方の質問に答える（Gemini）。
type HelpAnswerer interface {
	AnswerHelp(ctx context.Context, in HelpInput) (HelpRaw, error)
}

// HelpLinkDef は、案内できる画面。Gemini には Key と Hint だけを見せ、Label と Path は Go が決める。
type HelpLinkDef struct {
	Key     string
	Path    string // フロントのルート（src/App.tsx）に実在するパス
	Label   string
	LabelEn string
	Hint    string // どんな質問のときに選ぶか（プロンプトに入れる）
}

// HelpLinkGuide は、使い方のページの key（答えられないときの案内に使う）。
const HelpLinkGuide = "guide"

// HelpLinkDefs は、案内できる画面の一覧。Label はフロントの文言（texts/ja.ts・en.ts）に合わせる。
var HelpLinkDefs = []HelpLinkDef{
	{Key: HelpLinkGuide, Path: "/guide", Label: "使い方", LabelEn: "How it works", Hint: "使い方のページ（売るとき・買うときの流れ、写真の撮り方、金額の決め方、交渉の進め方）"},
	{Key: "help", Path: "/help", Label: "ヘルプセンター", LabelEn: "Help center", Hint: "よくある質問"},
	{Key: "restrictions", Path: "/help/restrictions", Label: "出品できないもの", LabelEn: "What can't be listed", Hint: "出品できないもの・確かめてから出品するものの一覧"},
	{Key: "safety", Path: "/help/safety", Label: "取引の安全", LabelEn: "Trade safety", Hint: "代金の預かり、発送の期限、自動完了、取り消しと返金、メッセージで送れないもの、通報、評価"},
	{Key: "legal", Path: "/legal", Label: "規約・ポリシー", LabelEn: "Terms & policies", Hint: "利用規約とプライバシーポリシー"},
	{Key: "sell", Path: "/sell/new", Label: "商品を売る", LabelEn: "Sell an item", Hint: "出品をはじめる画面"},
	{Key: "want", Path: "/want/new", Label: "探しものをする", LabelEn: "Look for something", Hint: "探しものの登録をはじめる画面"},
	{Key: "wants", Path: "/wants", Label: "探す", LabelEn: "Buy", Hint: "「探す」タブ（自分の探しものと、そのいまの状態。探しもの側のやること・金額を相談中・取引中）"},
	{Key: "sells", Path: "/sells", Label: "売る", LabelEn: "Sell", Hint: "「売る」タブ（出品した商品と、そのいまの状態。出品側のやること・金額を相談中・取引中）"},
	{Key: "todos", Path: "/todos", Label: "やることリスト", LabelEn: "To-do list", Hint: "やることリスト（購入手続き・発送・受け取り・取り消しへの返事・評価など、自分がすること）"},
	{Key: "notifications", Path: "/notifications", Label: "お知らせ", LabelEn: "Notices", Hint: "お知らせの一覧"},
	{Key: "orders", Path: "/orders", Label: "取引の履歴", LabelEn: "Trade history", Hint: "取引の一覧（発送・受け取り・取り消し・評価は、ここから取引の画面を開く）"},
	{Key: "mypage", Path: "/mypage", Label: "マイページ", LabelEn: "My page", Hint: "マイページ（アカウント、メールでも知らせる、もらった評価など）"},
	{Key: "profile", Path: "/mypage/profile", Label: "プロフィール", LabelEn: "Profile", Hint: "プロフィールの編集（ニックネーム・ひとこと・アイコン）"},
	{Key: "address", Path: "/mypage/address", Label: "住所", LabelEn: "Address", Hint: "お届け先の住所の登録"},
	{Key: "payment", Path: "/mypage/payment", Label: "支払い方法", LabelEn: "Payment method", Hint: "支払い方法の登録"},
	{Key: "language", Path: "/mypage/settings/language", Label: "言語", LabelEn: "Language", Hint: "表示の言語の切り替え"},
}

// NormalizeHelpQuestion は、質問の前後の空白を除く。空か、長すぎれば ok=false。
func NormalizeHelpQuestion(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n == 0 || n > MaxHelpQuestionLength {
		return "", false
	}
	return s, true
}

// NormalizeHelpHistory は、これまでのやりとりを Gemini に渡す形にする。
// role が user・assistant でないものと、本文が空のものは捨てる。新しい MaxHelpHistory 件だけ残し、各本文は MaxHelpHistoryText 文字で切る。
func NormalizeHelpHistory(turns []HelpTurn) []HelpTurn {
	out := make([]HelpTurn, 0, MaxHelpHistory)
	for _, t := range turns {
		if t.Role != HelpRoleUser && t.Role != HelpRoleAssistant {
			continue
		}
		text := strings.TrimSpace(truncate(strings.TrimSpace(t.Text), MaxHelpHistoryText))
		if text == "" {
			continue
		}
		out = append(out, HelpTurn{Role: t.Role, Text: text})
	}
	if len(out) > MaxHelpHistory {
		out = out[len(out)-MaxHelpHistory:]
	}
	return out
}

// HelpLang は、答える言語を決める。en のほか（空・知らない値）は ja。
func HelpLang(s string) Lang {
	if Lang(strings.ToLower(strings.TrimSpace(s))) == LangEn {
		return LangEn
	}
	return LangJa
}

// ResolveHelpLinks は、Gemini が選んだ key を、画面のリンク（label と path）に直す。
// 一覧にない key と、同じ key の繰り返しは捨てる。最大 MaxHelpLinks 件。必ず nil でない配列を返す。
func ResolveHelpLinks(keys []string, lang Lang) []HelpLink {
	out := make([]HelpLink, 0, MaxHelpLinks)
	seen := map[string]bool{}
	for _, k := range keys {
		if len(out) == MaxHelpLinks {
			break
		}
		k = strings.ToLower(strings.TrimSpace(k))
		if seen[k] {
			continue
		}
		for _, d := range HelpLinkDefs {
			if d.Key != k {
				continue
			}
			seen[k] = true
			label := d.Label
			if lang == LangEn {
				label = d.LabelEn
			}
			out = append(out, HelpLink{Label: label, Path: d.Path})
			break
		}
	}
	return out
}

// 答えが空のときの決まった文。
const (
	helpUnknownJa = "すみません、それについては分かりません。使い方のページを見てください。"
	helpUnknownEn = "Sorry, I don't know about that. Please see the \"How it works\" page."
)

// HelpUnknownAnswer は、答えられないときの決まった答え（known=false。使い方のページを案内する）。
func HelpUnknownAnswer(lang Lang) HelpAnswer {
	text := helpUnknownJa
	if lang == LangEn {
		text = helpUnknownEn
	}
	return HelpAnswer{Answer: text, Known: false, Links: ResolveHelpLinks([]string{HelpLinkGuide}, lang)}
}

// NormalizeHelpAnswer は、Gemini の答えを利用者に返す形にする。AI の出力は、ここを通してから返す。
//   - answer は前後の空白を除き、MaxHelpAnswerLength 文字で切る。空なら、決まった「分かりません」の答えにする
//   - link_keys は一覧と照らしてリンクに直す（ResolveHelpLinks）
//   - known=false で、リンクが1つもなければ、使い方のページを案内する
func NormalizeHelpAnswer(raw HelpRaw, lang Lang) HelpAnswer {
	text := strings.TrimSpace(truncate(strings.TrimSpace(raw.Answer), MaxHelpAnswerLength))
	if text == "" {
		return HelpUnknownAnswer(lang)
	}
	links := ResolveHelpLinks(raw.LinkKeys, lang)
	if !raw.Known && len(links) == 0 {
		links = ResolveHelpLinks([]string{HelpLinkGuide}, lang)
	}
	return HelpAnswer{Answer: text, Known: raw.Known, Links: links}
}
