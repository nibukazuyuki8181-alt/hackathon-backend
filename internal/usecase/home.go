package usecase

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// features.json は、ホームの特集（今の季節に探されているもの）。季節ごとにこのファイルを入れ替える。
//
//go:embed features.json
var featuresJSON []byte

type featureConfig struct {
	Season   string `json:"season"`
	Features []struct {
		ID         string `json:"id"`
		Title      string `json:"title"`
		Sub        string `json:"sub"`
		Lead       string `json:"lead"`
		Icon       string `json:"icon"`
		Categories []struct {
			Path  string `json:"path"`
			Label string `json:"label"`
		} `json:"categories"`
	} `json:"features"`
}

// HomeUsecase は、ホームの「街のようす」と特集。
type HomeUsecase struct {
	street     domain.StreetRepository
	categories domain.CategoryRepository
	features   featureConfig
	now        func() time.Time
}

// NewHomeUsecase を作る。
func NewHomeUsecase(street domain.StreetRepository, categories domain.CategoryRepository, now func() time.Time) (*HomeUsecase, error) {
	var f featureConfig
	if err := json.Unmarshal(featuresJSON, &f); err != nil {
		return nil, fmt.Errorf("features: %w", err)
	}
	return &HomeUsecase{street: street, categories: categories, features: f, now: now}, nil
}

// StreetWindow は「街のようす」に出す期間。
const StreetWindow = 7 * 24 * time.Hour

// StreetView は「街のようす」の1行。分類の名前だけ（だれの取引か・商品名・金額は出さない）。
type StreetView struct {
	Kind     domain.StreetEventKind
	Category string
	At       time.Time
}

// Street は「街のようす」の出来事を新しい順に返す。
func (u *HomeUsecase) Street(ctx context.Context, limit int) ([]StreetView, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	cats, err := u.categories.List(ctx)
	if err != nil {
		return nil, err
	}
	label := map[uint32]string{}
	for _, c := range cats {
		label[c.ID] = c.Label
	}
	evs, err := u.street.Events(ctx, u.now().Add(-StreetWindow), limit)
	if err != nil {
		return nil, err
	}
	out := make([]StreetView, 0, len(evs))
	for _, e := range evs {
		out = append(out, StreetView{Kind: e.Kind, Category: label[e.CategoryID], At: e.At})
	}
	return out, nil
}

// FeatureCategory は特集の中の分類1つ。
type FeatureCategory struct {
	CategoryID uint32
	Label      string
	Path       string
	Demand     int // この分類（とその1つ上の分類）で募集中の探しものの数
}

// FeatureView は特集1つ。
type FeatureView struct {
	ID, Title, Sub, Lead, Icon string
	No                         int
	Demand                     int // 特集全体で探している人（同じ探しものは1回だけ数える）
	Categories                 []FeatureCategory
}

// Features は特集の一覧と、季節の見出し。
func (u *HomeUsecase) Features(ctx context.Context) (string, []FeatureView, error) {
	cats, err := u.categories.List(ctx)
	if err != nil {
		return "", nil, err
	}
	byName := map[string]domain.Category{}
	for _, c := range cats {
		byName[c.Name] = c
	}
	demand, err := u.street.DemandByCategory(ctx)
	if err != nil {
		return "", nil, err
	}
	// 分類そのものと、1つ上の分類（中分類で登録した探しもの）を数える
	near := func(c domain.Category) []uint32 {
		ids := []uint32{c.ID}
		if c.ParentID != nil {
			ids = append(ids, *c.ParentID)
		}
		return ids
	}
	out := make([]FeatureView, 0, len(u.features.Features))
	for i, f := range u.features.Features {
		v := FeatureView{ID: f.ID, Title: f.Title, Sub: f.Sub, Lead: f.Lead, Icon: f.Icon, No: i + 1}
		seen := map[uint32]bool{}
		for _, fc := range f.Categories {
			c, ok := byName[fc.Path]
			if !ok {
				slog.WarnContext(ctx, "feature category not found", "feature", f.ID, "path", fc.Path)
				continue
			}
			n := 0
			for _, id := range near(c) {
				n += demand[id]
				if !seen[id] {
					seen[id] = true
					v.Demand += demand[id]
				}
			}
			lbl := fc.Label
			if lbl == "" {
				lbl = c.Label
			}
			v.Categories = append(v.Categories, FeatureCategory{CategoryID: c.ID, Label: lbl, Path: c.Name, Demand: n})
		}
		out = append(out, v)
	}
	return u.features.Season, out, nil
}
