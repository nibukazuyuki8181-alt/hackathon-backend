package usecase

import (
	"context"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

type memStreet struct {
	events []domain.StreetEvent
	demand map[uint32]int
}

func (m *memStreet) Events(context.Context, time.Time, int) ([]domain.StreetEvent, error) {
	return m.events, nil
}
func (m *memStreet) DemandByCategory(context.Context) (map[uint32]int, error) { return m.demand, nil }

type treeCategories struct{}

func (treeCategories) List(context.Context) ([]domain.Category, error) {
	p := func(id uint32) *uint32 { return &id }
	return []domain.Category{
		{ID: 100, Label: "家電・スマホ・カメラ", Name: "家電・スマホ・カメラ"},
		{ID: 110, ParentID: p(100), Label: "オーディオ", Name: "家電・スマホ・カメラ > オーディオ"},
		{ID: 111, ParentID: p(110), Label: "イヤホン", Name: "家電・スマホ・カメラ > オーディオ > イヤホン", Leaf: true},
		{ID: 107, ParentID: p(100), Label: "モバイルバッテリー", Name: "家電・スマホ・カメラ > スマホ周辺機器・充電器 > モバイルバッテリー", Leaf: true},
	}, nil
}

func TestHome(t *testing.T) {
	ctx := context.Background()
	st := &memStreet{
		events: []domain.StreetEvent{{Kind: domain.StreetAgreed, CategoryID: 111, At: time.Now()}},
		demand: map[uint32]int{111: 2, 110: 1, 100: 5},
	}
	uc, err := NewHomeUsecase(st, treeCategories{}, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	evs, _ := uc.Street(ctx, 0)
	if len(evs) != 1 || evs[0].Category != "イヤホン" || evs[0].Kind != domain.StreetAgreed {
		t.Errorf("street = %+v", evs)
	}
	season, fs, err := uc.Features(ctx)
	if err != nil || season == "" || len(fs) < 4 {
		t.Fatalf("features = %q %d %v", season, len(fs), err)
	}
	var gift FeatureView
	for _, f := range fs {
		if f.ID == "gift" {
			gift = f
		}
	}
	// イヤホン: 自分（2）と1つ上のオーディオ（1）。大分類（5）は数えない。見つからない分類は飛ばす
	if len(gift.Categories) != 1 || gift.Categories[0].Label != "イヤホン" || gift.Categories[0].Demand != 3 || gift.Demand != 3 || gift.No != 2 {
		t.Errorf("gift = %+v", gift)
	}
}
