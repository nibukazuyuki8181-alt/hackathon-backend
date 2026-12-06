package domain

import (
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

// 取引のあとの評価（12/5 に、新しい流れに合わせて戻した）。
// 取引が終わったあと（受け取り済み。自動完了を含む）に、当事者がそれぞれ1回だけ相手を評価する。
// もらった星とコメントは、本人にも、取引の相手にも見せる（利用者の信用につながるため）。
// ただし公開するのは、その取引で両方が評価し終えたときか、受け取りから14日たって評価の受け付けが終わったとき。
// それまでは、相手が付けた評価は見えない（先に見て、仕返しの評価を付けるのを避けるため）。
// 平均・件数・一覧に数えるのは、公開された評価だけ。

// MaxRatingComment は、評価のひとことの最大の文字数。
const MaxRatingComment = 200

// RateWindow は、取引が終わってから、評価を受け付ける期間。過ぎたら評価できず、片方だけの評価も公開する。
// 「探す」「売る」タブで評価をうながすのも、この間だけ。
const RateWindow = 14 * 24 * time.Hour

// Rating は、自分が相手に付けた評価。
type Rating struct {
	Stars   uint8
	Comment string
}

// NormalizeRating は、星（1〜5）とひとこと（任意・200文字まで）を確かめて整える。
func NormalizeRating(stars int, comment string) (Rating, bool) {
	comment = strings.TrimSpace(comment)
	if stars < 1 || stars > 5 || utf8.RuneCountInString(comment) > MaxRatingComment {
		return Rating{}, false
	}
	return Rating{Stars: uint8(stars), Comment: comment}, true
}

// RatingOpen は、評価の受け付け中か（受け取りから14日以内）。受け取りの日時が分からない古い取引は、受け付けを終わったものとして扱う。
func RatingOpen(deliveredAt *time.Time, now time.Time) bool {
	return deliveredAt != nil && now.Sub(*deliveredAt) <= RateWindow
}

// CanRate は、その取引を評価できるか（終わっていて、受け付け中で、まだ自分が評価していない）。
func CanRate(status OrderStatus, mine *Rating, deliveredAt *time.Time, now time.Time) bool {
	return status == OrderDelivered && mine == nil && RatingOpen(deliveredAt, now)
}

// RatingPublic は、その取引の評価を公開してよいか: 両方が評価し終えたか、評価の受け付けが終わった（受け取りから14日たった）。
func RatingPublic(bothRated bool, deliveredAt *time.Time, now time.Time) bool {
	return bothRated || !RatingOpen(deliveredAt, now)
}

// PublicBefore は、「受け取りがこの時刻より前の取引は、評価の受け付けが終わっている」という境目（SQL で公開済みを選ぶのに使う）。
func PublicBefore(now time.Time) time.Time { return now.Add(-RateWindow) }

// ReceivedRating は、もらった評価（公開されたもの）。RaterName は評価した人の表示名（取引の画面でも相手に見えている名前）。
type ReceivedRating struct {
	Stars     uint8
	Comment   string
	Role      Side   // 評価された人の、その取引での立場（seller / buyer）
	ItemName  string // その取引の商品名（本人向けの一覧にだけ出す）
	RaterName string // 評価した人の表示名
	CreatedAt time.Time
}

// RecentRatingsLimit は、プロフィールに出す評価の数。MyRatingsLimit は、本人向けの一覧の数。
const (
	RecentRatingsLimit = 5
	MyRatingsLimit     = 50
)

// RatingAverage は、受けた評価の平均を小数1桁にそろえる。0件なら nil（「評価はまだありません」）。
func RatingAverage(avg float64, count int) *float64 {
	if count <= 0 {
		return nil
	}
	v := math.Round(avg*10) / 10
	return &v
}

// 評価できないときのエラー。
var (
	ErrNotDelivered = errorString("order is not delivered") // 取引がまだ終わっていない
	ErrAlreadyRated = errorString("order is already rated") // もう評価した
	ErrRatingClosed = errorString("rating is closed")       // 評価の受け付けが終わった（受け取りから14日たった）
)
