package usecase

import (
	"context"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

type memUsage struct {
	counts map[string]int
}

func (m *memUsage) Increment(_ context.Context, userID uint64, kind domain.AIUsageKind, day time.Time) (int, error) {
	if m.counts == nil {
		m.counts = map[string]int{}
	}
	k := string(kind) + "/" + day.Format("2006-01-02") + "/" + string(rune('0'+userID))
	m.counts[k]++
	return m.counts[k], nil
}

// 写真の読み取りと文章の読み取りには、1人あたりの1日の上限がある（それぞれ別に数える。日付が変わると戻る）。
func TestAIDailyLimit(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 4, 23, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	usage := &memUsage{}

	imgs, st, ai := &memImages{}, &memStorage{files: map[string][]byte{}}, &fakeAI{}
	up := NewImageUsecase(imgs, st)
	an := NewAnalyzeUsecase(imgs, st, memCategories{}, ai).WithDailyLimit(usage, 2, clock)
	alice, bob := domain.User{ID: 1}, domain.User{ID: 2}
	img, err := up.Upload(ctx, alice, domain.ImageMain, pngBytes(10, 10))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := an.Analyze(ctx, alice, []uint64{img.ID}, ""); err != nil {
			t.Fatalf("analyze %d: %v", i+1, err)
		}
	}
	_, err = an.Analyze(ctx, alice, []uint64{img.ID}, "")
	if codeOf(err) != "ai_daily_limit" || kindOf(err) != domain.KindTooManyRequests {
		t.Fatalf("third analyze: %v", err)
	}
	// 入力の誤りは数えない（Gemini を呼ぶ前に断るので）
	if _, err := an.Analyze(ctx, alice, nil, ""); codeOf(err) != "invalid_images" {
		t.Errorf("bad input: %v", err)
	}

	// 文章の読み取りは別に数える。ほかの人の回数とも別
	intents, _ := newIntentUC(ai)
	intents.now = clock
	intents.WithAIDailyLimit(usage, 2)
	for i := 0; i < 2; i++ {
		if _, err := intents.Parse(ctx, alice, "Ankerの充電器がほしい"); err != nil {
			t.Fatalf("parse %d: %v", i+1, err)
		}
	}
	if _, err := intents.Parse(ctx, alice, "Ankerの充電器がほしい"); codeOf(err) != "ai_daily_limit" {
		t.Errorf("third parse: %v", err)
	}
	if _, err := intents.Parse(ctx, bob, "Ankerの充電器がほしい"); err != nil {
		t.Errorf("another user: %v", err)
	}
	// 日付（UTC）が変わると、また使える
	now = now.Add(2 * time.Hour)
	if _, err := an.Analyze(ctx, alice, []uint64{img.ID}, ""); err != nil {
		t.Errorf("next day: %v", err)
	}
}

func TestOverDailyLimit(t *testing.T) {
	if domain.OverDailyLimit(100, 100) || !domain.OverDailyLimit(101, 100) {
		t.Error("the limit-th call is allowed, the next is not")
	}
	if domain.OverDailyLimit(1_000_000, 0) {
		t.Error("0 means no limit")
	}
}
