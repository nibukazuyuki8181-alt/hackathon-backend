package usecase

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// ResearchUsecase は、出品の下調べ。商品が特定できるとき（型番・書名など）に、その商品の公開情報を調べて要約を持たせる。
// 要約は一致の判定と交渉係に渡し、「中学生が読めるハッピーエンドの小説」のような漠然とした探しものにも合わせられるようにする。
type ResearchUsecase struct {
	items      domain.ItemRepository
	knowledge  domain.KnowledgeRepository
	categories domain.CategoryRepository
	jobs       domain.JobRepository
	ai         domain.ItemResearcher // nil なら下調べをしない
	now        func() time.Time
}

// NewResearchUsecase を作る。
func NewResearchUsecase(items domain.ItemRepository, knowledge domain.KnowledgeRepository, categories domain.CategoryRepository,
	jobs domain.JobRepository, ai domain.ItemResearcher, now func() time.Time) *ResearchUsecase {
	return &ResearchUsecase{items: items, knowledge: knowledge, categories: categories, jobs: jobs, ai: ai, now: now}
}

// Research は1つの出品を下調べし、終わったらマッチングの job を積む。
// AI が混んでいるときだけ ErrAIBusy を返して、あとでやり直す。それ以外の失敗は下調べなしでマッチングに進む。
func (u *ResearchUsecase) Research(ctx context.Context, itemID uint64) error {
	item, err := u.items.FindDetail(ctx, itemID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if item.Status == domain.ItemActive && u.ai != nil {
		if err := u.research(ctx, item); errors.Is(err, domain.ErrAIBusy) {
			return err
		} else if err != nil {
			slog.WarnContext(ctx, "research failed", "item_id", itemID, "error", err)
		}
	}
	return u.jobs.Enqueue(ctx, domain.JobMatchItem, itemID, 0)
}

func (u *ResearchUsecase) research(ctx context.Context, item domain.ItemDetail) error {
	if text, ok, err := u.knowledge.CachedKnowledge(ctx, item.CategoryID, item.Name, u.now().Add(-domain.KnowledgeCacheFor)); err != nil {
		return err
	} else if ok {
		return u.knowledge.SetKnowledge(ctx, item.ID, text)
	}
	catName := ""
	if cats, err := u.categories.List(ctx); err == nil {
		for _, c := range cats {
			if c.ID == item.CategoryID {
				catName = c.Name
			}
		}
	}
	text, err := u.ai.ResearchItem(ctx, domain.ResearchInput{CategoryName: catName, Name: item.Name, Attributes: item.Attributes, Description: item.Description})
	if err != nil {
		return err
	}
	text = cleanKnowledge(text)
	slog.InfoContext(ctx, "item researched", "item_id", item.ID, "found", text != "", "runes", utf8.RuneCountInString(text))
	return u.knowledge.SetKnowledge(ctx, item.ID, text)
}

// cleanKnowledge は、特定できなかった印（UNKNOWN）を空にし、長すぎる要約を切る。
func cleanKnowledge(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(strings.ToUpper(s), "UNKNOWN") {
		return ""
	}
	if utf8.RuneCountInString(s) > domain.MaxKnowledgeRunes {
		s = string([]rune(s)[:domain.MaxKnowledgeRunes]) + "…"
	}
	return s
}
