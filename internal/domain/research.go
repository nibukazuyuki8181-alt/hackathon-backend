package domain

import (
	"context"
	"time"
)

// MaxKnowledgeRunes は、下調べの要約の最大の文字数。
const MaxKnowledgeRunes = 1200

// KnowledgeCacheFor は、同じカテゴリ・同じ商品名の下調べを使い回す期間（デモ用データの入れ直しで調べ直さない）。
const KnowledgeCacheFor = 30 * 24 * time.Hour

// ResearchInput は下調べの入力。出品の公開してよい情報だけ（金額・進め方は入れない）。
type ResearchInput struct {
	CategoryName string
	Name         string
	Attributes   []Attribute
	Description  string
}

// ItemResearcher は、商品が特定できるときに、その商品の公開情報を調べて要約する（Gemini ＋ Google 検索）。
// 特定できなければ空文字を返す。
type ItemResearcher interface {
	ResearchItem(ctx context.Context, in ResearchInput) (string, error)
}

// KnowledgeRepository は下調べの保存。
type KnowledgeRepository interface {
	SetKnowledge(ctx context.Context, itemID uint64, text string) error
	// CachedKnowledge は、同じカテゴリ・同じ商品名で since 以降に調べた要約（なければ ok=false）。
	CachedKnowledge(ctx context.Context, categoryID uint32, name string, since time.Time) (text string, ok bool, err error)
}
