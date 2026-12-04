package domain

import (
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

// 取引のあとの評価（12/5 に、新しい流れに合わせて戻した）。
// 取引が終わったあと（受け取り済み。自動完了を含む）に、当事者がそれぞれ1回だけ相手を評価する。
// 相手が自分に付けた星・コメントは返さない（平均と件数だけ。仕返しの評価を避けるため）。

// MaxRatingComment は、評価のひとことの最大の文字数。
const MaxRatingComment = 200

// RateWindow は、取引が終わってから、エージェントタブで評価をうながす期間（そのあとも、取引の画面からは評価できる）。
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

// CanRate は、その取引を評価できるか（終わっていて、まだ自分が評価していない）。
func CanRate(status OrderStatus, mine *Rating) bool {
	return status == OrderDelivered && mine == nil
}

// RatingAverage は、受けた評価の平均を小数1桁にそろえる。0件なら nil（「評価はまだありません」）。
func RatingAverage(avg float64, count int) *float64 {
	if count <= 0 {
		return nil
	}
	v := math.Round(avg*10) / 10
	return &v
}

// ShouldPromptRating は、エージェントタブの「あなたの番」に評価を出すか（受け取りから14日以内だけ）。
func ShouldPromptRating(deliveredAt *time.Time, now time.Time) bool {
	return deliveredAt != nil && now.Sub(*deliveredAt) <= RateWindow
}

// 評価できないときのエラー。
var (
	ErrNotDelivered = errorString("order is not delivered") // 取引がまだ終わっていない
	ErrAlreadyRated = errorString("order is already rated") // もう評価した
)
