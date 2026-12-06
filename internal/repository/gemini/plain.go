package gemini

import (
	"regexp"
	"strings"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// 対話型の3つ（使い方を聞く・音声の書き起こし・返信アシスト）は、出力の形（JSON Schema）を指定せず、
// 決まった書き方のふつうの文章で答えさせて、ここで読む（形を指定すると、返事が遅くなることが多かった。12/5 の計測）。
// モデルが書き方を守らなくても、安全な側に倒す。読んだ結果は、これまでどおり domain の検査を通してから使う。

var (
	// 行の先頭の印（全角のコロン・前後の空白・飾りの記号・大文字小文字のゆれを受け入れる）
	scoreLine       = regexp.MustCompile(`(?i)^[\s*#>\-・]*SCORE\s*[:：]\s*\**\s*([0-9０-９]{1,3})`)
	unconfirmedLine = regexp.MustCompile(`(?i)^[\s*#>\-・]*UNCONFIRMED\s*[:：]\s*(.*)$`)
	preferredLine   = regexp.MustCompile(`(?i)^[\s*#>\-・]*PREFERRED\s*[:：]\s*\**\s*([0-9０-９]{1,2})`)
	reasonLine      = regexp.MustCompile(`(?i)^[\s*#>\-・]*REASON\s*[:：]\s*(.*)$`)
	knownLine       = regexp.MustCompile(`(?i)^[\s*#>\-・]*KNOWN\s*[:：]\s*(.*)$`)
	linksLine       = regexp.MustCompile(`(?i)^[\s*#>\-・]*LINKS\s*[:：]\s*(.*)$`)
	// 答えの本文の前置き（「答え:」「ANSWER:」）
	answerLabel = regexp.MustCompile(`(?i)^[\s*#>\-・]*(ANSWER|答え|回答)\s*[:：]\s*`)
	// コードの囲み（``` や ```text）だけの行
	fenceLine = regexp.MustCompile("^\\s*```[a-zA-Z]*\\s*$")
	// 文案の行の先頭の番号・記号（「1. 」「2)」「③」「- 」「・」）
	bulletPrefix = regexp.MustCompile(`^\s*(?:[-*・•●▶]+|[0-9０-９]{1,2}\s*[.．)）:：、]|[（(][0-9０-９]{1,2}[)）]|[①-⑨])\s*`)
	// 人の文には出てこない、アンダースコアでつないだ英字（snake_case）
	strayToken = regexp.MustCompile(`[A-Za-z]+_[A-Za-z_]+`)
	// 文案の前置きの行（「文案:」「返信の文案は以下のとおりです:」など、コロンで終わる短い行）
	headingLine = regexp.MustCompile(`^.{0,30}[:：]\s*$`)
)

// lines は、答えを行に分ける（コードの囲みだけの行は除く）。
func lines(text string) []string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if fenceLine.MatchString(l) {
			continue
		}
		out = append(out, l)
	}
	return out
}

// parseHelpText は、使い方の質問の答え（1行目 KNOWN、2行目 LINKS、3行目から本文）を読む。
//   - KNOWN の行がない・yes でも no でもないときは、known=false（分からない側に倒す）。このとき、リンクは使い方のページだけにする
//   - 「KNOWN:」「LINKS:」の行は、どこに書かれていても本文から除く（本文に混ざった印を、利用者に見せない）
//   - 本文の前置き（「答え:」）は除く
//
// 本文が空のとき・key が一覧にないときの扱いは、domain.NormalizeHelpAnswer に任せる。
func parseHelpText(text string) domain.HelpRaw {
	var raw domain.HelpRaw
	sawKnown := false
	var body []string
	for _, l := range lines(text) {
		if m := knownLine.FindStringSubmatch(l); m != nil {
			if !sawKnown { // 最初の1つだけを使う
				sawKnown = true
				v := strings.ToLower(strings.Trim(strings.TrimSpace(m[1]), "。.「」\"'`*"))
				raw.Known = v == "yes" || v == "true"
			}
			continue
		}
		if m := linksLine.FindStringSubmatch(l); m != nil {
			if raw.LinkKeys == nil {
				raw.LinkKeys = []string{}
				for _, k := range strings.FieldsFunc(m[1], func(r rune) bool {
					return r == ',' || r == '、' || r == '，' || r == ' ' || r == '　' || r == '[' || r == ']' || r == '"' || r == '`'
				}) {
					raw.LinkKeys = append(raw.LinkKeys, strings.TrimSpace(k))
				}
			}
			continue
		}
		body = append(body, l)
	}
	raw.Answer = strings.TrimSpace(answerLabel.ReplaceAllString(strings.TrimSpace(strings.Join(body, "\n")), ""))
	if !sawKnown {
		raw.Known, raw.LinkKeys = false, []string{domain.HelpLinkGuide}
	}
	return raw
}

// noSpeechMark は、人の声がないときにモデルが書く印。
const noSpeechMark = "[NO_SPEECH]"

// noSpeechLike は、印のゆれ（大文字小文字・かっこの種類・空白）。
var noSpeechLike = regexp.MustCompile(`(?i)[\[［【(（]?\s*NO[_\s-]?SPEECH\s*[\]］】)）]?`)

// parseVoiceText は、書き起こしの答えを読む。聞き取れる言葉がなければ空文字。
// 印（[NO_SPEECH]）がどこかに書かれていたら、ほかに文字があっても「言葉なし」にする
// （無音の録音から作られた言葉を返さない。印を利用者の入力欄に入れない）。
func parseVoiceText(text string) string {
	if noSpeechLike.MatchString(text) {
		return ""
	}
	text = strings.TrimSpace(strings.Join(lines(text), "\n"))
	text = unquote(text)
	return text
}

// parseReplyLines は、返信の文案（1行に1つ）を読む。読めた行だけを返す。
// 行の先頭の番号・記号、全体を囲むかぎかっこ、前置きの行（コロンで終わる短い行）、書き損じの行は除く。
// 数と長さ、送れない文案を捨てるのは、domain.NormalizeReplySuggestions に任せる。
func parseReplyLines(text string) []string {
	out := []string{}
	for _, l := range lines(text) {
		l = strings.TrimSpace(bulletPrefix.ReplaceAllString(l, ""))
		l = unquote(l)
		// 道具の名前のような英字のつづり（navigate_to_payment など）が混ざった行は、モデルの書き損じなので捨てる
		if l == "" || headingLine.MatchString(l) || strayToken.MatchString(l) {
			continue
		}
		out = append(out, l)
	}
	return out
}

// unquote は、文の全体を囲むかぎかっこ・引用符を外す（文の途中にも同じ記号があるときは、外さない）。
func unquote(s string) string {
	for _, q := range [][2]string{{"「", "」"}, {"『", "』"}, {"\"", "\""}, {"“", "”"}} {
		if len(s) <= len(q[0])+len(q[1]) || !strings.HasPrefix(s, q[0]) || !strings.HasSuffix(s, q[1]) {
			continue
		}
		inner := s[len(q[0]) : len(s)-len(q[1])]
		if strings.Contains(inner, q[0]) || strings.Contains(inner, q[1]) {
			continue
		}
		return strings.TrimSpace(inner)
	}
	return s
}

// parseJudgeText は、採点の答え（SCORE / UNCONFIRMED / PREFERRED / REASON の4行）を読む。
// SCORE の行が読めなければ ok=false（採点できなかった）。UNCONFIRMED が読めない・ないときは「確かめられなかった条件なし」とせず、
// 安全な側に倒すために "unknown" を1つ入れる（「一致の可能性あり」になる）。点数の範囲などの検査は domain.NormalizeJudgement に任せる。
func parseJudgeText(text string) (domain.MatchJudgement, bool) {
	j := domain.MatchJudgement{Scored: true}
	gotScore, gotUnconfirmed := false, false
	for _, l := range lines(text) {
		switch {
		case !gotScore && scoreLine.MatchString(l):
			j.Score, gotScore = atoiWide(scoreLine.FindStringSubmatch(l)[1]), true
		case !gotUnconfirmed && unconfirmedLine.MatchString(l):
			gotUnconfirmed = true
			j.UnconfirmedKeys = []string{}
			v := strings.TrimSpace(unconfirmedLine.FindStringSubmatch(l)[1])
			if v == "" || strings.Contains(v, "なし") || strings.EqualFold(strings.Trim(v, "。.「」\"'`*[]"), "none") {
				continue
			}
			for _, k := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == '、' || r == '，' || r == '[' || r == ']' }) {
				if k = strings.Trim(strings.TrimSpace(k), "\"'`*「」"); k != "" {
					j.UnconfirmedKeys = append(j.UnconfirmedKeys, k)
				}
			}
		case preferredLine.MatchString(l):
			j.PreferredHits = atoiWide(preferredLine.FindStringSubmatch(l)[1])
		case reasonLine.MatchString(l):
			j.Reason = strings.TrimSpace(reasonLine.FindStringSubmatch(l)[1])
		}
	}
	if !gotUnconfirmed {
		j.UnconfirmedKeys = []string{"unknown"}
	}
	return j, gotScore
}

// atoiWide は、全角の数字も読む（読めなければ 0）。
func atoiWide(s string) int {
	n := 0
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			n = n*10 + int(r-'0')
		case r >= '０' && r <= '９':
			n = n*10 + int(r-'０')
		}
	}
	return n
}
