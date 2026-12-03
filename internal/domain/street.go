package domain

import (
	"context"
	"time"
)

// StreetEventKind は、ホームの「街のようす」に流す出来事の種類。
type StreetEventKind string

const (
	StreetItemListed   StreetEventKind = "item_listed"   // 商品が買い手を探しに出かけた（出品）
	StreetIntentListed StreetEventKind = "intent_listed" // 探しものが出かけた（探しものの登録）
	StreetMet          StreetEventKind = "met"           // 商品と探しものが出会った（交渉の開始）
	StreetAgreed       StreetEventKind = "agreed"        // 相談がまとまった
	StreetCompleted    StreetEventKind = "completed"     // 新しい持ち主のもとへ（取引の成立）
	StreetFailed       StreetEventKind = "failed"        // 今回はまとまらなかった
)

// StreetEvent は「街のようす」の出来事1つ。だれの取引か、商品名、金額は持たない（分類だけ）。
type StreetEvent struct {
	Kind       StreetEventKind
	CategoryID uint32
	At         time.Time
}

// StreetRepository は「街のようす」の出来事を状態から作る（専用のテーブルは持たない）。
type StreetRepository interface {
	// Events は since 以降の出来事を新しい順に最大 limit 件。相手役（テスト用アカウント）の出品・探しものの登録は入れない
	// （デモ用データの入れ直しで一度に流れないように）。交渉の出来事は入れる。
	Events(ctx context.Context, since time.Time, limit int) ([]StreetEvent, error)
	// DemandByCategory は、募集中の探しものの数を分類ごとに数える。
	DemandByCategory(ctx context.Context) (map[uint32]int, error)
}
