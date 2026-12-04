package domain

import (
	"strings"
	"testing"
	"time"
)

func TestNormalizeRating(t *testing.T) {
	if r, ok := NormalizeRating(5, "  丁寧でした  "); !ok || r.Stars != 5 || r.Comment != "丁寧でした" {
		t.Errorf("ok rating = %+v %v", r, ok)
	}
	if r, ok := NormalizeRating(1, ""); !ok || r.Comment != "" {
		t.Errorf("the comment is optional: %+v %v", r, ok)
	}
	if _, ok := NormalizeRating(3, strings.Repeat("あ", 200)); !ok {
		t.Error("200 characters is allowed")
	}
	for _, stars := range []int{0, 6, -1} {
		if _, ok := NormalizeRating(stars, ""); ok {
			t.Errorf("stars %d must be rejected", stars)
		}
	}
	if _, ok := NormalizeRating(3, strings.Repeat("あ", 201)); ok {
		t.Error("201 characters must be rejected")
	}
}

func TestCanRate(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	recent, old := now.Add(-time.Hour), now.Add(-RateWindow-time.Second)
	mine := &Rating{Stars: 4}
	for _, s := range []OrderStatus{OrderAwaitingShipment, OrderShipped, OrderCancelled} {
		if CanRate(s, nil, &recent, now) {
			t.Errorf("%s: not finished yet", s)
		}
	}
	if !CanRate(OrderDelivered, nil, &recent, now) || CanRate(OrderDelivered, mine, &recent, now) {
		t.Error("delivered and not yet rated by me")
	}
	// 受け取りから14日たつと、評価の受け付けは終わる
	if CanRate(OrderDelivered, nil, &old, now) || CanRate(OrderDelivered, nil, nil, now) {
		t.Error("closed after 14 days")
	}
}

// 公開のタイミング: 両方が評価し終えたとき、または受け取りから14日たったとき。
func TestRatingPublic(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	at := func(d time.Duration) *time.Time { v := now.Add(-d); return &v }
	cases := []struct {
		name      string
		both      bool
		delivered *time.Time
		want      bool
	}{
		{"片方だけ・受け付け中 → 見えない", false, at(time.Hour), false},
		{"片方だけ・14日ちょうど → まだ受け付け中", false, at(RateWindow), false},
		{"片方だけ・14日を過ぎた → 見える", false, at(RateWindow + time.Second), true},
		{"両方そろった → すぐ見える", true, at(time.Hour), true},
		{"両方そろった・14日を過ぎた", true, at(RateWindow + time.Hour), true},
	}
	for _, c := range cases {
		if got := RatingPublic(c.both, c.delivered, now); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
		// 受け付け中かどうかは、公開の条件と表裏になる（片方だけのとき）
		if !c.both && RatingOpen(c.delivered, now) == c.want {
			t.Errorf("%s: open and public must be opposite", c.name)
		}
	}
	if !PublicBefore(now).Equal(now.Add(-RateWindow)) {
		t.Error("PublicBefore")
	}
}

func TestRatingAverage(t *testing.T) {
	if RatingAverage(0, 0) != nil {
		t.Error("no ratings: null")
	}
	if v := RatingAverage(4.75, 4); v == nil || *v != 4.8 {
		t.Errorf("4.75 -> %v", v)
	}
	if v := RatingAverage(5, 1); v == nil || *v != 5 {
		t.Errorf("5 -> %v", v)
	}
}
