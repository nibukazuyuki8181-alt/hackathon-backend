package domain

import "context"

// DemandRepository は、特集に出す「探している人の数」を状態から数える（専用のテーブルは持たない）。
type DemandRepository interface {
	// DemandByCategory は、募集中の探しものの数を分類ごとに数える。
	DemandByCategory(ctx context.Context) (map[uint32]int, error)
}
