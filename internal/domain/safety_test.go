package domain

import (
	"strings"
	"testing"
	"time"
)

// S3: 購入者の申請で、未発送のまま発送の期限を過ぎていれば、相手の同意なしで成立する。
func TestCancelIsImmediate(t *testing.T) {
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	past, future := now.Add(-time.Second), now.Add(time.Second)
	cases := []struct {
		name     string
		by       Side
		status   OrderStatus
		deadline *time.Time
		want     bool
	}{
		{"期限を過ぎた・未発送・購入者", SideBuyer, OrderAwaitingShipment, &past, true},
		{"期限ちょうどは、まだ過ぎていない", SideBuyer, OrderAwaitingShipment, &now, false},
		{"期限の前は、相手の同意が要る", SideBuyer, OrderAwaitingShipment, &future, false},
		{"発送されたあとは、期限を過ぎていても相手の同意が要る", SideBuyer, OrderShipped, &past, false},
		{"出品者の申請は、すぐには成立しない", SideSeller, OrderAwaitingShipment, &past, false},
		{"期限がない取引（古いデータ）は、相手の同意が要る", SideBuyer, OrderAwaitingShipment, nil, false},
	}
	for _, c := range cases {
		if got := CancelIsImmediate(c.by, c.status, c.deadline, now); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

// 取り消しの申請に答えがないまま期限を過ぎたら、申請どおりに成立させる（12/8）。
func TestCancelSettlesWithoutAnswer(t *testing.T) {
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	old, recent := now.Add(-CancelAnswerWithin), now.Add(-CancelAnswerWithin+time.Second)
	past, future := now.Add(-time.Second), now.Add(time.Second)
	cases := []struct {
		name        string
		by          Side
		status      OrderStatus
		deadline    *time.Time
		requestedAt *time.Time
		want        bool
	}{
		{"3日たっても答えがない（出品者の申請）", SideSeller, OrderAwaitingShipment, &future, &old, true},
		{"3日たっても答えがない（発送のあと）", SideBuyer, OrderShipped, &past, &old, true},
		{"まだ3日たっていない", SideSeller, OrderAwaitingShipment, &future, &recent, false},
		{"購入者の申請で、未発送のまま発送の期限を過ぎた", SideBuyer, OrderAwaitingShipment, &past, &recent, true},
		{"発送の期限を過ぎても、発送のあとなら3日を待つ", SideBuyer, OrderShipped, &past, &recent, false},
		{"受け取り済みの取引は対象外", SideBuyer, OrderDelivered, &past, &old, false},
		{"取り消し済みの取引は対象外", SideBuyer, OrderCancelled, &past, &old, false},
	}
	for _, c := range cases {
		if got := CancelSettlesWithoutAnswer(c.by, c.status, c.deadline, c.requestedAt, now); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

// 出品者には、購入の前の会話を、購入者が1通送るまで見せない（12/8）。購入者にはいつも見せる。当事者以外には見せない。
func TestConversationVisibleTo(t *testing.T) {
	const buyer, seller, other = 1, 2, 3
	base := Conversation{BuyerID: buyer, SellerID: seller, NegotiationStatus: NegAgreed}
	asked := base
	asked.Last = &Message{ID: 1, SenderID: buyer}
	ordered := base
	ordered.OrderID = 9
	cases := []struct {
		name string
		c    Conversation
		user uint64
		want bool
	}{
		{"購入者は、まとまった時点から見られる", base, buyer, true},
		{"出品者は、購入者が送る前は見られない", base, seller, false},
		{"出品者は、購入者が送ったあとは見られる", asked, seller, true},
		{"出品者は、売れたあとは見られる", ordered, seller, true},
		{"当事者以外は見られない", ordered, other, false},
	}
	for _, c := range cases {
		if got := c.c.VisibleTo(c.user); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

// S2: 発送から9日たって、受け取りの確認も取り消しの申請もなければ、自動で受け取り済みにする。
func TestAutoCompleteDecision(t *testing.T) {
	now := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	due, early := now.Add(-time.Minute), now.Add(3*time.Hour)
	cases := []struct {
		name            string
		status          OrderStatus
		cancelRequested bool
		at              *time.Time
		want            AutoCompleteAction
		wait            time.Duration
	}{
		{"9日たった", OrderShipped, false, &due, AutoCompleteNow, 0},
		{"ちょうどその時刻", OrderShipped, false, &now, AutoCompleteNow, 0},
		{"まだ早い（job が早く動いた）→ その時刻まで待つ", OrderShipped, false, &early, AutoCompleteWait, 3 * time.Hour},
		{"取り消しの申請に答えが出ていない → 完了せずに、また見る", OrderShipped, true, &due, AutoCompleteWait, 24 * time.Hour},
		{"もう受け取り済み", OrderDelivered, false, &due, AutoCompleteSkip, 0},
		{"取り消された", OrderCancelled, false, &due, AutoCompleteSkip, 0},
		{"まだ発送されていない", OrderAwaitingShipment, false, nil, AutoCompleteSkip, 0},
	}
	for _, c := range cases {
		got, wait := AutoCompleteDecision(c.status, c.cancelRequested, c.at, now)
		if got != c.want || wait != c.wait {
			t.Errorf("%s: got %v %v", c.name, got, wait)
		}
	}
}

// S4: 取り消しの理由。reason_code がなければ other。自由記述は任意。
func TestNormalizeCancelReason(t *testing.T) {
	for in, want := range map[string]CancelReasonCode{"": CancelOther, "not_shipped": CancelNotShipped, "not_as_described": CancelNotAsDescribed,
		"mistake": CancelMistake, "other": CancelOther, " mistake ": CancelMistake} {
		code, note, ok := NormalizeCancelReason(in, "  届きません  ")
		if !ok || code != want || note != "届きません" {
			t.Errorf("%q: got %q %q %v", in, code, note, ok)
		}
	}
	if _, note, ok := NormalizeCancelReason("not_shipped", ""); !ok || note != "" {
		t.Error("the note is optional")
	}
	if _, _, ok := NormalizeCancelReason("changed_my_mind", ""); ok {
		t.Error("unknown code")
	}
	if _, _, ok := NormalizeCancelReason("other", strings.Repeat("あ", 501)); ok {
		t.Error("note over 500 characters")
	}
}

func TestTradeTermsAndDays(t *testing.T) {
	d := TradeTerms{}.OrDefault()
	if Days(d.ShipWithin) != 7 || Days(d.AutoCompleteAfter) != 9 || Days(72*time.Hour) != 3 {
		t.Errorf("defaults = %d %d", Days(d.ShipWithin), Days(d.AutoCompleteAfter))
	}
	// デモ用に短くした期限は、切り上げて1日と出す
	if got := (TradeTerms{ShipWithin: 10 * time.Minute}).OrDefault(); got.ShipWithin != 10*time.Minute || Days(got.ShipWithin) != 1 {
		t.Errorf("override = %v", got)
	}
}

func TestNormalizeReport(t *testing.T) {
	ok := Report{TargetType: ReportOrder, TargetID: 12, ReasonCode: "not_shipped", Note: "  1週間たっても発送されません  "}
	got, msg := NormalizeReport(ok)
	if msg != "" || got.Note != "1週間たっても発送されません" {
		t.Errorf("ok report: %q %+v", msg, got)
	}
	for name, mod := range map[string]func(*Report){
		"知らない対象":   func(r *Report) { r.TargetType = "user" },
		"対象なし":     func(r *Report) { r.TargetID = 0 },
		"知らない理由":   func(r *Report) { r.ReasonCode = "boring" },
		"理由なし":     func(r *Report) { r.ReasonCode = "" },
		"長すぎるひとこと": func(r *Report) { r.Note = strings.Repeat("あ", 501) },
	} {
		r := ok
		mod(&r)
		if _, msg := NormalizeReport(r); msg == "" {
			t.Errorf("%s: should be rejected", name)
		}
	}
	for _, code := range ReportReasons {
		r := ok
		r.ReasonCode, r.Note = code, ""
		if _, msg := NormalizeReport(r); msg != "" {
			t.Errorf("reason %s: %s", code, msg)
		}
	}
}
