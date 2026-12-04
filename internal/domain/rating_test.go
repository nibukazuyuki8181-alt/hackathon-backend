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
	mine := &Rating{Stars: 4}
	for _, s := range []OrderStatus{OrderAwaitingShipment, OrderShipped, OrderCancelled} {
		if CanRate(s, nil) {
			t.Errorf("%s: not finished yet", s)
		}
	}
	if !CanRate(OrderDelivered, nil) || CanRate(OrderDelivered, mine) {
		t.Error("delivered and not yet rated by me")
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

// エージェントタブで評価をうながすのは、受け取りから14日以内だけ。
func TestShouldPromptRating(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	at := func(d time.Duration) *time.Time { v := now.Add(-d); return &v }
	if !ShouldPromptRating(at(time.Hour), now) || !ShouldPromptRating(at(14*24*time.Hour), now) {
		t.Error("within 14 days")
	}
	if ShouldPromptRating(at(14*24*time.Hour+time.Second), now) || ShouldPromptRating(nil, now) {
		t.Error("after 14 days, or never delivered")
	}
}
