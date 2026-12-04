package domain

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// 文の中の金額を見つける決まり。相手側に渡す説明文から金額を伏せる（MaskMoney）のと、
// 交渉係の発言に金額が書かれていないかを確かめる（containsMoney）のに使う。
//
// 金額として扱うもの:
//   - 数字＋円・万・千（12,800円、１万５千、3万）、¥＋数字
//   - 漢数字＋円（五千円、一万二千円）、漢数字＋万・千（三万、二万五千）
//   - 3桁ごとに区切った数字（12,800）
//   - 金額の言葉のすぐあとの数字（定価 12800、予算は5000）
//
// 金額として扱わないもの（普通の文を壊さないように）:
//   - 単位や助数詞が続く数字（10000mAh、65W、2020年、3万人、5千回、1,000個）
//   - 言葉の一部の「万」「千」（万年筆、千葉、万が一）
var (
	// 数字＋円・万・千（「1万5千円」のように続くものも1つにまとめる）
	numberWithUnit = regexp.MustCompile(`[0-9０-９][0-9０-９,，.．]*\s*(?:万円|万|千円|千|円)(?:\s*[0-9０-９][0-9０-９,，]*\s*(?:千円|千|円))?`)
	// ¥＋数字
	yenSign = regexp.MustCompile(`[¥￥]\s*[0-9０-９][0-9０-９,，]*`)
	// 漢数字（万・千を含むか、円で終わる）。「数千円」「数万」も金額として扱う
	kanjiNumber = regexp.MustCompile(`[一二三四五六七八九〇十百千万数]*[一二三四五六七八九十百数][万千][一二三四五六七八九〇十百千]*円?|[一二三四五六七八九〇十百千万]+円`)
	// 3桁ごとに区切った数字
	groupedNumber = regexp.MustCompile(`[0-9０-９]{1,3}(?:[,，][0-9０-９]{3})+`)
	// 金額の言葉のすぐあとの数字（3桁以上）
	pricedNumber = regexp.MustCompile(`(?:定価|価格|値段|金額|予算|上限|下限|希望額|購入額|買値|売値|即決)(?:は|が|を|で|も|の|:|：|\s|約|およそ)*([0-9０-９]{3,})`)
)

// notMoneyAfter は、数字のすぐあとに続いたら「金額ではない」と分かる文字（助数詞・単位の先頭）。
const notMoneyAfter = "年月日時分秒人名個回枚台本冊点倍歳才番号階件型式製代世度位級丁目匹頭着足組箱袋缶杯皿通話巻票品種色画ヶ%％°"

// span は、文の中の範囲（バイト位置）。
type span struct{ start, end int }

// followedByUnit は、s[end:] が単位・助数詞で始まるか（英字・カタカナ・決まった漢字）。
func followedByUnit(s string, end int) bool {
	r, _ := utf8.DecodeRuneInString(s[end:])
	if r == utf8.RuneError {
		return false
	}
	return unicode.Is(unicode.Latin, r) || unicode.Is(unicode.Katakana, r) || strings.ContainsRune(notMoneyAfter, r)
}

func endsWithYen(s string) bool { return strings.HasSuffix(s, "円") }

// moneySpans は、文の中の金額の範囲を、重なりをまとめて前から順に返す。
func moneySpans(s string) []span {
	var out []span
	add := func(loc []int, needNoUnit bool) {
		if needNoUnit && !endsWithYen(s[loc[0]:loc[1]]) && followedByUnit(s, loc[1]) {
			return
		}
		out = append(out, span{loc[0], loc[1]})
	}
	for _, loc := range numberWithUnit.FindAllStringIndex(s, -1) {
		add(loc, true) // 「3万人」「5千回」は金額ではない
	}
	for _, loc := range yenSign.FindAllStringIndex(s, -1) {
		add(loc, false)
	}
	for _, loc := range kanjiNumber.FindAllStringIndex(s, -1) {
		add(loc, true) // 「三千人」「一万回」は金額ではない
	}
	for _, loc := range groupedNumber.FindAllStringIndex(s, -1) {
		add(loc, true) // 「1,000個」「10,000mAh」は金額ではない
	}
	for _, loc := range pricedNumber.FindAllStringSubmatchIndex(s, -1) {
		add(loc[2:4], true)
	}
	if len(out) < 2 {
		return out
	}
	sort.Slice(out, func(i, j int) bool { return out[i].start < out[j].start })
	merged := out[:1]
	for _, sp := range out[1:] {
		last := &merged[len(merged)-1]
		if sp.start <= last.end {
			if sp.end > last.end {
				last.end = sp.end
			}
			continue
		}
		merged = append(merged, sp)
	}
	return merged
}

// MaskMoney は、文の中の金額を「［金額］」に置き換える。
func MaskMoney(s string) string {
	spans := moneySpans(s)
	if len(spans) == 0 {
		return s
	}
	var b strings.Builder
	pos := 0
	for _, sp := range spans {
		b.WriteString(s[pos:sp.start])
		b.WriteString("［金額］")
		pos = sp.end
	}
	b.WriteString(s[pos:])
	return b.String()
}

// bareNumber は、単位のない3桁以上の数字（「5000でどうですか」など）。
var bareNumber = regexp.MustCompile(`[0-9０-９][0-9０-９,，]{2,}`)

// containsMoney は、交渉係の発言に金額らしきものが書かれているか。
// 発言には金額を書かない決まりなので、説明文より厳しく見る: 単位のない3桁以上の数字も金額として扱う。
// 仕様の数字（10000mAh、65W、2020年）と型番（A1651）は許す。
func containsMoney(s string) bool {
	if len(moneySpans(s)) > 0 {
		return true
	}
	for _, loc := range bareNumber.FindAllStringIndex(s, -1) {
		// 型番（A1651、WH-1000XM4）の数字は金額ではない
		if prev, _ := utf8.DecodeLastRuneInString(s[:loc[0]]); unicode.Is(unicode.Latin, prev) || prev == '-' {
			continue
		}
		if !followedByUnit(s, loc[1]) {
			return true
		}
	}
	return false
}

// プロンプトでは、利用者の文章を <<< と >>> で区切って「データ」として渡す。
// 文章の中に同じ記号があると区切りが壊れる（データの外に出たように見せられる）ので、見た目の近い無害な文字に置き換える。
var (
	openDelimiter  = regexp.MustCompile(`[<＜]{3,}`)
	closeDelimiter = regexp.MustCompile(`[>＞]{3,}`)
)

// NeutralizeDelimiters は、文章の中の <<< と >>>（3つ以上の連続。全角も）を、区切りにならない文字（‹ ›）に置き換える。
// 2つまでの < > （「A > B」「<<」など）はそのまま残す。
func NeutralizeDelimiters(s string) string {
	s = openDelimiter.ReplaceAllStringFunc(s, func(m string) string { return strings.Repeat("‹", utf8.RuneCountInString(m)) })
	return closeDelimiter.ReplaceAllStringFunc(s, func(m string) string { return strings.Repeat("›", utf8.RuneCountInString(m)) })
}
