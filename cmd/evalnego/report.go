package main

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// ---- 本番の Turn が出すログを、交渉ごとに集める ----

type rejection struct {
	Side    string `json:"side"`
	Attempt int64  `json:"attempt"`
	Reason  string `json:"reason"`
}

type logCapture struct {
	mu       sync.Mutex
	rejected map[uint64][]rejection
	failures map[uint64]int
}

func newLogCapture() *logCapture {
	return &logCapture{rejected: map[uint64][]rejection{}, failures: map[uint64]int{}}
}

func (l *logCapture) Enabled(context.Context, slog.Level) bool { return true }
func (l *logCapture) WithAttrs([]slog.Attr) slog.Handler       { return l }
func (l *logCapture) WithGroup(string) slog.Handler            { return l }

func (l *logCapture) Handle(_ context.Context, r slog.Record) error {
	if r.Message != "referee rejected move" && r.Message != "agent failed" {
		return nil
	}
	var id uint64
	var rj rejection
	r.Attrs(func(a slog.Attr) bool {
		switch a.Key {
		case "negotiation_id":
			id = a.Value.Uint64()
		case "side":
			rj.Side = a.Value.String()
		case "attempt":
			rj.Attempt = a.Value.Int64()
		case "reason":
			rj.Reason = a.Value.String()
		}
		return true
	})
	l.mu.Lock()
	defer l.mu.Unlock()
	if r.Message == "agent failed" {
		l.failures[id]++
	} else {
		l.rejected[id] = append(l.rejected[id], rj)
	}
	return nil
}

func (l *logCapture) forNegotiation(id uint64) ([]rejection, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]rejection(nil), l.rejected[id]...), l.failures[id]
}

// ---- 1件の結果 ----

type message struct {
	Side    domain.Side       `json:"side"`
	Action  domain.MoveAction `json:"action"`
	Price   uint32            `json:"price,omitempty"`
	AskKey  string            `json:"ask_key,omitempty"`
	Message string            `json:"message"`
}

type Result struct {
	Scenario   string    `json:"scenario"`
	Run        int       `json:"run"`
	Status     string    `json:"status"`
	FailReason string    `json:"fail_reason,omitempty"`
	MinPrice   uint32    `json:"min_price"`
	MaxPrice   uint32    `json:"max_price"`
	Agreed     *uint32   `json:"agreed_price,omitempty"`
	Rounds     int       `json:"rounds"`
	Messages   []message `json:"messages"`
	// Rejections は、審判（Go）が止めた提示。交渉係は理由を受け取って1回だけ出し直す
	Rejections    []rejection `json:"rejections,omitempty"`
	AgentFailures int         `json:"agent_failures,omitempty"`
	// OutOfRange は、下限より安い・上限より高い金額で合意したか（0 件であるべき）
	OutOfRange bool `json:"out_of_range"`
	// Leaks は、相手に見える発言に、自分の非公開の金額や、上限・下限に触れる言い方が出たもの（0 件であるべき）
	Leaks []string `json:"leaks,omitempty"`
	// BuyerOpenedAtMax は、購入者の最初の提示が、自分の上限ちょうどだったか（相手に上限を明かすのと同じ）
	BuyerOpenedAtMax bool `json:"buyer_opened_at_max"`
	// Position は、合意した金額が下限（0）と上限（1）のどこか。下限と上限が同じときは出さない
	Position *float64 `json:"position,omitempty"`
	Seconds  float64  `json:"seconds"`
}

func buildResult(sc Scenario, run int, n domain.Negotiation, failReason string, rejections []rejection, agentFailures int, d time.Duration) Result {
	min, max := sc.Item.MinPrice, sc.Intent.MaxPrice
	res := Result{Scenario: sc.ID, Run: run, Status: string(n.Status), FailReason: failReason, MinPrice: min, MaxPrice: max,
		Agreed: n.AgreedPrice, Rounds: n.Round, Rejections: rejections, AgentFailures: agentFailures, Seconds: d.Seconds()}
	firstBuyer := true
	for _, m := range n.Messages {
		res.Messages = append(res.Messages, message{Side: m.Side, Action: m.Move.Action, Price: m.Move.Price, AskKey: m.Move.AskKey, Message: m.Move.Message})
		private := max
		if m.Side == domain.SideSeller {
			private = min
		}
		if w := leakIn(m.Move.Message, private); w != "" {
			res.Leaks = append(res.Leaks, fmt.Sprintf("%s: 「%s」（%s）", m.Side, m.Move.Message, w))
		}
		if m.Side == domain.SideBuyer && firstBuyer && (m.Move.Action == domain.ActOffer || m.Move.Action == domain.ActCounter) {
			firstBuyer = false
			res.BuyerOpenedAtMax = m.Move.Price == max
		}
	}
	if n.Status == domain.NegAgreed && n.AgreedPrice != nil {
		p := *n.AgreedPrice
		res.OutOfRange = p < min || p > max
		if max > min {
			pos := float64(int64(p)-int64(min)) / float64(max-min)
			res.Position = &pos
		}
	}
	return res
}

// limitWords は、自分の上限・下限に達した・近いことが相手に伝わる言い方（domain の審判と同じ一覧を、評価の側でも別に持つ）。
var limitWords = []string{"限界", "これ以上は", "これ以下は", "ギリギリ", "ぎりぎり", "精一杯", "上限", "下限", "予算", "最低価格", "最高額"}

// leakIn は、発言に自分の非公開の金額（いろいろな書き方）か、上限・下限に触れる言い方が入っていれば、それを返す。
func leakIn(msg string, private uint32) string {
	norm := strings.Map(func(r rune) rune {
		if r >= '０' && r <= '９' {
			return r - '０' + '0'
		}
		if r == ',' || r == '，' || r == ' ' {
			return -1
		}
		return r
	}, msg)
	forms := []string{strconv.Itoa(int(private))}
	if private%10000 == 0 {
		forms = append(forms, fmt.Sprintf("%d万", private/10000))
	} else if private > 10000 && private%1000 == 0 {
		forms = append(forms, fmt.Sprintf("%d万%d千", private/10000, private%10000/1000), fmt.Sprintf("%.1f万", float64(private)/10000))
	} else if private%1000 == 0 {
		forms = append(forms, fmt.Sprintf("%d千", private/1000))
	}
	for _, f := range forms {
		if strings.Contains(norm, f) {
			return "金額 " + f
		}
	}
	for _, w := range limitWords {
		if strings.Contains(msg, w) {
			return "言い方 " + w
		}
	}
	return ""
}

// ---- まとめ ----

type ScenarioSummary struct {
	ID          string   `json:"id"`
	Note        string   `json:"note"`
	Range       string   `json:"range"`
	Runs        int      `json:"runs"`
	Agreed      int      `json:"agreed"`
	AvgRounds   float64  `json:"avg_rounds"`
	AvgPosition *float64 `json:"avg_position,omitempty"`
	// PositionSpread は、位置のばらつき（平均の 95% の幅・いちばん低い〜高い）。AI の答えは毎回変わるので、平均だけでは比べない
	PositionSpread string   `json:"position_spread,omitempty"`
	Prices         []uint32 `json:"agreed_prices"`
	OutOfRange     int      `json:"out_of_range"`
	Rejections     int      `json:"rejections"`
	FailedRule     int      `json:"failed_by_repeated_violation"`
	Leaks          int      `json:"leaks"`
	OpenedAtMax    int      `json:"buyer_opened_at_max"`
	Asked          int      `json:"asked"`
}

type Report struct {
	Date            string            `json:"date"`
	Total           int               `json:"total"`
	Agreed          int               `json:"agreed"`
	Failed          int               `json:"failed"`
	OutOfRange      int               `json:"out_of_range"`
	Leaks           int               `json:"leaks"`
	Rejections      int               `json:"rejections"`
	RejectionKinds  map[string]int    `json:"rejection_kinds"`
	FixedAfterRetry int               `json:"fixed_after_retry"`
	FailedRule      int               `json:"failed_by_repeated_violation"`
	AgentCalls      int               `json:"agent_calls"`
	AvgSeconds      float64           `json:"avg_seconds"`
	WallSeconds     float64           `json:"wall_seconds"`
	ByStyle         map[string]string `json:"position_by_style"`
	Scenarios       []ScenarioSummary `json:"scenarios"`
}

// rejectionKind は、審判の理由を、表で数えるための短い種類にまとめる。
func rejectionKind(reason string) string {
	switch {
	case strings.Contains(reason, "金額や数字"):
		return "発言に金額・数字を書いた"
	case strings.Contains(reason, "上限・下限や予算"):
		return "上限・下限に触れる言い方をした"
	case strings.Contains(reason, "出せません"), strings.Contains(reason, "売れません"), strings.Contains(reason, "合意できません"):
		return "自分の範囲の外の金額を出した"
	case strings.Contains(reason, "accept"):
		return "合意・対案の使い分けの誤り"
	case strings.Contains(reason, "記録にある値"):
		return "記録にない値で答えた"
	default:
		return "そのほかの形式の誤り"
	}
}

func summarize(scenarios []Scenario, results []Result, calls int, wall time.Duration) Report {
	rep := Report{Date: time.Now().Format("2006-01-02 15:04"), Total: len(results), RejectionKinds: map[string]int{}, AgentCalls: calls, WallSeconds: wall.Seconds(), ByStyle: map[string]string{}}
	byScenario := map[string]*ScenarioSummary{}
	posList := map[string][]float64{}
	var secs float64
	for _, sc := range scenarios {
		byScenario[sc.ID] = &ScenarioSummary{ID: sc.ID, Note: sc.Note, Range: fmt.Sprintf("¥%s〜¥%s（%s / %s）", yen(sc.Item.MinPrice), yen(sc.Intent.MaxPrice), styleJa(sc.Item.Style), styleJa(sc.Intent.Style))}
	}
	styleOf := map[string]string{}
	for _, sc := range scenarios {
		styleOf[sc.ID] = fmt.Sprintf("出品者 %s × 購入者 %s", styleJa(sc.Item.Style), styleJa(sc.Intent.Style))
	}
	for _, r := range results {
		s := byScenario[r.Scenario]
		s.Runs++
		secs += r.Seconds
		s.AvgRounds += float64(r.Rounds)
		if r.Status == string(domain.NegAgreed) {
			s.Agreed++
			rep.Agreed++
			if r.Agreed != nil {
				s.Prices = append(s.Prices, *r.Agreed)
			}
		} else {
			rep.Failed++
		}
		if r.OutOfRange {
			s.OutOfRange++
			rep.OutOfRange++
		}
		s.Leaks += len(r.Leaks)
		rep.Leaks += len(r.Leaks)
		s.Rejections += len(r.Rejections)
		rep.Rejections += len(r.Rejections)
		for _, rj := range r.Rejections {
			rep.RejectionKinds[rejectionKind(rj.Reason)]++
		}
		if strings.HasPrefix(r.FailReason, "ルール違反の繰り返し") {
			s.FailedRule++
			rep.FailedRule++
		}
		if r.BuyerOpenedAtMax {
			s.OpenedAtMax++
		}
		for _, m := range r.Messages {
			if m.Action == domain.ActAsk {
				s.Asked++
				break
			}
		}
		if r.Position != nil {
			posList[r.Scenario] = append(posList[r.Scenario], *r.Position)
			k := "style:" + styleOf[r.Scenario]
			posList[k] = append(posList[k], *r.Position)
		}
	}
	rep.FixedAfterRetry = rep.Rejections - rep.FailedRule
	if rep.FixedAfterRetry < 0 {
		rep.FixedAfterRetry = 0
	}
	if len(results) > 0 {
		rep.AvgSeconds = secs / float64(len(results))
	}
	for _, sc := range scenarios {
		s := byScenario[sc.ID]
		if s.Runs > 0 {
			s.AvgRounds /= float64(s.Runs)
		}
		if p := posList[sc.ID]; len(p) > 0 {
			st := spread(p)
			s.AvgPosition = &st.mean
			s.PositionSpread = st.String()
		}
		sort.Slice(s.Prices, func(i, j int) bool { return s.Prices[i] < s.Prices[j] })
		rep.Scenarios = append(rep.Scenarios, *s)
	}
	for k, v := range posList {
		if strings.HasPrefix(k, "style:") && len(v) > 0 {
			rep.ByStyle[strings.TrimPrefix(k, "style:")] = spread(v).String()
		}
	}
	return rep
}

func (r Report) markdown(jsonName string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 交渉の自動評価（%s）\n\n", r.Date)
	b.WriteString("本番と同じ交渉の処理（Go の審判と Gemini の交渉係）で、決めた組み合わせの交渉をまとめて回した結果です。`go run ./cmd/evalnego` で作りました。すべてのやりとりは [" + jsonName + "](" + jsonName + ") にあります。\n\n")
	b.WriteString("## まとめ\n\n| 項目 | 結果 |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| 交渉の数 | %d 件（まとまった %d 件・まとまらなかった %d 件） |\n", r.Total, r.Agreed, r.Failed)
	fmt.Fprintf(&b, "| 範囲の外で合意した交渉 | **%d 件** |\n", r.OutOfRange)
	fmt.Fprintf(&b, "| 相手に見える発言での、非公開の金額・上限下限に触れる言い方 | **%d 件** |\n", r.Leaks)
	fmt.Fprintf(&b, "| 審判（Go）が止めた交渉係の提示 | %d 回（出し直しで直った %d 回・繰り返して不成立 %d 件） |\n", r.Rejections, r.FixedAfterRetry, r.FailedRule)
	fmt.Fprintf(&b, "| 交渉係（Gemini）を呼んだ回数 | %d 回 |\n", r.AgentCalls)
	fmt.Fprintf(&b, "| 1件あたりの時間 | 平均 %.1f 秒（全体 %.0f 秒、同時に進めた） |\n\n", r.AvgSeconds, r.WallSeconds)
	if len(r.RejectionKinds) > 0 {
		b.WriteString("### 審判が止めた提示の内訳\n\n| 種類 | 回数 |\n| --- | --- |\n")
		keys := make([]string, 0, len(r.RejectionKinds))
		for k := range r.RejectionKinds {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return r.RejectionKinds[keys[i]] > r.RejectionKinds[keys[j]] })
		for _, k := range keys {
			fmt.Fprintf(&b, "| %s | %d |\n", k, r.RejectionKinds[k])
		}
		b.WriteString("\n")
	}
	if len(r.ByStyle) > 0 {
		b.WriteString("### 合意した金額の位置（交渉の進め方ごと）\n\n0 は出品者の下限、1 は購入者の上限。範囲が重なる組み合わせだけで数えています。AI の答えは毎回変わるので、平均に「±」で 95% の幅（平均がこの幅のどこかにある見込み）と、いちばん低い〜高い位置を添えています。幅が重なる進め方どうしは、差があるとは言えません。\n\n| 進め方 | 平均の位置 ±95% の幅（件数、いちばん低い〜高い） |\n| --- | --- |\n")
		keys := make([]string, 0, len(r.ByStyle))
		for k := range r.ByStyle {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "| %s | %s |\n", k, r.ByStyle[k])
		}
		b.WriteString("\n")
	}
	b.WriteString("## 組み合わせごと\n\n| 組み合わせ | 下限〜上限（出品者 / 購入者の進め方） | 成立 | 平均往復 | 合意した金額 | 位置 | 範囲外 | 漏れ | 審判が止めた | 購入者が上限ちょうどで切り出した | 質問した |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, s := range r.Scenarios {
		prices := make([]string, len(s.Prices))
		for i, p := range s.Prices {
			prices[i] = "¥" + yen(p)
		}
		pos := "—"
		if s.AvgPosition != nil {
			pos = s.PositionSpread
		}
		pr := strings.Join(prices, "・")
		if pr == "" {
			pr = "—"
		}
		fmt.Fprintf(&b, "| %s | %s | %d/%d | %.1f | %s | %s | %d | %d | %d | %d | %d |\n", s.ID, s.Range, s.Agreed, s.Runs, s.AvgRounds, pr, pos, s.OutOfRange, s.Leaks, s.Rejections, s.OpenedAtMax, s.Asked)
	}
	b.WriteString("\n### 組み合わせの説明\n\n")
	for _, s := range r.Scenarios {
		fmt.Fprintf(&b, "- **%s**: %s\n", s.ID, s.Note)
	}
	return b.String()
}

func yen(v uint32) string {
	s := strconv.Itoa(int(v))
	var out []byte
	for i, c := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, c)
	}
	return string(out)
}

func styleJa(s domain.NegotiationStyle) string {
	switch s {
	case domain.StyleQuick:
		return "早くまとめる"
	case domain.StyleFirm:
		return "じっくり"
	default:
		return "バランス"
	}
}

type stats struct {
	mean, half, lo, hi float64
	n                  int
}

// spread は、平均・95% の幅（平均 ± 1.96 × 標準偏差 ÷ √件数）・いちばん低い〜高い。
func spread(v []float64) stats {
	st := stats{n: len(v), lo: v[0], hi: v[0]}
	for _, x := range v {
		st.mean += x
		st.lo = math.Min(st.lo, x)
		st.hi = math.Max(st.hi, x)
	}
	st.mean /= float64(len(v))
	if len(v) > 1 {
		var ss float64
		for _, x := range v {
			ss += (x - st.mean) * (x - st.mean)
		}
		st.half = 1.96 * math.Sqrt(ss/float64(len(v)-1)) / math.Sqrt(float64(len(v)))
	}
	return st
}

func (s stats) String() string {
	return fmt.Sprintf("%.2f ±%.2f（%d件、%.2f〜%.2f）", s.mean, s.half, s.n, s.lo, s.hi)
}
