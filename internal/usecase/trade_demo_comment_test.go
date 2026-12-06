package usecase

import (
	"testing"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// 相手役の評価のひとことは、取引ごとに決まり（同じ取引なら同じ文）、評価される人の立場に合う文から選ぶ
func TestDemoRatingComment(t *testing.T) {
	seen := map[string]bool{}
	for id := uint64(1); id <= 10; id++ {
		c := demoRatingComment(id, domain.SideSeller)
		if c != demoRatingComment(id, domain.SideSeller) {
			t.Fatalf("order %d: not stable", id)
		}
		found := false
		for _, x := range demoRatingComments[domain.SideSeller] {
			found = found || x == c
		}
		if !found {
			t.Fatalf("order %d: %q is not a seller comment", id, c)
		}
		seen[c] = true
	}
	if len(seen) < 3 {
		t.Errorf("comments are not varied: %v", seen)
	}
}
