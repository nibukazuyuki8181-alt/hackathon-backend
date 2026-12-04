package domain

import (
	"context"
	"time"
)

// JobType は、バックグラウンドで行う処理の種類。
type JobType string

const (
	JobMatchItem         JobType = "match_item"         // 出品に合う探しものを探す
	JobMatchIntent       JobType = "match_intent"       // 探しものに合う出品を探す
	JobNegotiateTurn     JobType = "negotiate_turn"     // 交渉の1手を進める
	JobExpireNegotiation JobType = "expire_negotiation" // 確認の期限切れ（3日ルール）
	JobSendEmail         JobType = "send_email"
	JobResearchItem      JobType = "research_item" // 出品の下調べ（終わったら match_item を積む）
	// JobResearchSeed は、相手役（テスト用アカウント）の出品の下調べ。ほかの job がないときだけ進める
	// （デモ用データの入れ直しで大量に積まれても、来場者のマッチングや交渉を待たせない）
	JobResearchSeed JobType = "research_seed"
	// JobAutoCompleteOrder は、発送から一定の日数がたった取引を、自動で受け取り済みにする（RefID は取引）
	JobAutoCompleteOrder JobType = "auto_complete_order"
)

// Job は jobs の1行。
type Job struct {
	ID       uint64
	Type     JobType
	RefID    uint64
	Attempts int
}

// JobRepository は jobs の取り出しと結果の記録。
type JobRepository interface {
	// Claim は、types のうち実行できる job を1つ取り出し、lease の間だけ自分のものにする（SELECT … FOR UPDATE SKIP LOCKED）。
	// 処理中のまま lease が切れた job（インスタンスが止まった など）も取り出し直す。そのときは attempts を1つ増やす。なければ ok=false。
	Claim(ctx context.Context, types []JobType, lease time.Duration) (job Job, ok bool, err error)
	Done(ctx context.Context, id uint64) error
	// Retry は、after 後にもう一度実行する。attempts を1つ増やす。
	Retry(ctx context.Context, id uint64, after time.Duration, reason string) error
	// Postpone は、回数に数えずに after 後へ延ばす（同時に進める交渉の上限で待たされたときなど）。
	Postpone(ctx context.Context, id uint64, after time.Duration) error
	Fail(ctx context.Context, id uint64, reason string) error
	Enqueue(ctx context.Context, t JobType, refID uint64, after time.Duration) error
}
