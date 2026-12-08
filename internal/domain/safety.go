package domain

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"
)

// 取引の安全のルール（04_要件一覧/取引の安全のルール.md）のうち、取引（orders）に関わる決まり。

// PayoutStatus は、預かった代金の状態（S1。決済はモック）。
// 支払われた代金は運営が預かり（held）、購入者が受け取ると出品者の売上になる（released）。取り消しが成立したら購入者に返す（refunded）。
type PayoutStatus string

const (
	PayoutHeld     PayoutStatus = "held"
	PayoutReleased PayoutStatus = "released"
	PayoutRefunded PayoutStatus = "refunded"
)

// TradeTerms は、取引の期限の設定（3日ルールと同じように、環境変数で変えられる。デモでは短くできる）。
type TradeTerms struct {
	ShipWithin        time.Duration // 購入の確定から、発送するまでの期限（S3。既定 7日）
	AutoCompleteAfter time.Duration // 発送から、受け取りの確認がなくても自動で完了するまで（S2。既定 9日）
}

// DefaultTradeTerms は既定の期限。
var DefaultTradeTerms = TradeTerms{ShipWithin: 7 * 24 * time.Hour, AutoCompleteAfter: 9 * 24 * time.Hour}

// OrDefault は、決まっていない（0 以下の）期限を既定の値にする。
func (t TradeTerms) OrDefault() TradeTerms {
	if t.ShipWithin <= 0 {
		t.ShipWithin = DefaultTradeTerms.ShipWithin
	}
	if t.AutoCompleteAfter <= 0 {
		t.AutoCompleteAfter = DefaultTradeTerms.AutoCompleteAfter
	}
	return t
}

// Days は、期限を日数にする（画面に「7日以内」と出すため。端数は切り上げ）。
func Days(d time.Duration) int {
	const day = 24 * time.Hour
	return int((d + day - 1) / day)
}

// CancelReasonCode は、取り消しの申請の理由（S4）。
type CancelReasonCode string

const (
	CancelNotShipped     CancelReasonCode = "not_shipped"      // 発送されない
	CancelNotAsDescribed CancelReasonCode = "not_as_described" // 説明と違う
	CancelMistake        CancelReasonCode = "mistake"          // まちがえて購入した
	CancelOther          CancelReasonCode = "other"            // そのほか
)

// NormalizeCancelReason は、理由を確かめる。reason_code がなければ other。知らない値なら ok=false。
// 自由記述は任意（500文字まで）。
func NormalizeCancelReason(code, note string) (CancelReasonCode, string, bool) {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > MaxCancelReason {
		return "", "", false
	}
	switch c := CancelReasonCode(strings.TrimSpace(code)); c {
	case "":
		return CancelOther, note, true
	case CancelNotShipped, CancelNotAsDescribed, CancelMistake, CancelOther:
		return c, note, true
	}
	return "", "", false
}

// CancelIsImmediate は、取り消しの申請が、相手の同意なしですぐに成立するか（S3）。
// 購入者の申請で、まだ発送されておらず、発送の期限を過ぎているとき（「売れたのに送られない」ときの出口）。
func CancelIsImmediate(by Side, status OrderStatus, shipDeadline *time.Time, now time.Time) bool {
	return by == SideBuyer && status == OrderAwaitingShipment && shipDeadline != nil && now.After(*shipDeadline)
}

// CancelAnswerWithin は、取り消しの申請に相手が答えるまでの期限（12/8）。
// 過ぎても答えがなければ、申請どおり取り消しを成立させる（答えない側が不利になる形。取引がいつまでも終わらないのを防ぐ）。
const CancelAnswerWithin = 3 * 24 * time.Hour

// CancelSettlesWithoutAnswer は、出ている取り消しの申請を、相手の答えを待たずに成立させてよいか（12/8）。
//   - 申請から CancelAnswerWithin がたっても、相手が答えていない
//   - 購入者の申請で、未発送のまま発送の期限を過ぎた（申請したのが期限の前でも、期限を過ぎた時点で S3 の出口を使える）
func CancelSettlesWithoutAnswer(by Side, status OrderStatus, shipDeadline, requestedAt *time.Time, now time.Time) bool {
	if status != OrderAwaitingShipment && status != OrderShipped {
		return false
	}
	if requestedAt != nil && !now.Before(requestedAt.Add(CancelAnswerWithin)) {
		return true
	}
	return CancelIsImmediate(by, status, shipDeadline, now)
}

// AutoCompleteAction は、自動完了の仕事が動いたときにすること。
type AutoCompleteAction int

const (
	AutoCompleteSkip AutoCompleteAction = iota // もう終わっている（受け取り済み・取り消し・未発送）。何もしない
	AutoCompleteWait                           // まだ早い・取り消しの申請に答えが出ていない。待ってからもう一度見る
	AutoCompleteNow                            // 受け取り済みにする
)

// cancelPendingRecheck は、取り消しの申請に答えが出るのを待って、自動完了をもう一度見るまでの間隔。
const cancelPendingRecheck = 24 * time.Hour

// AutoCompleteDecision は、発送から一定の日数がたった取引を、自動で受け取り済みにしてよいか（S2）。
// まだ発送済みで、取り消しの申請が出ていなければ完了する。
func AutoCompleteDecision(status OrderStatus, cancelRequested bool, autoCompleteAt *time.Time, now time.Time) (AutoCompleteAction, time.Duration) {
	if status != OrderShipped || autoCompleteAt == nil {
		return AutoCompleteSkip, 0
	}
	if autoCompleteAt.After(now) {
		return AutoCompleteWait, autoCompleteAt.Sub(now)
	}
	if cancelRequested {
		return AutoCompleteWait, cancelPendingRecheck
	}
	return AutoCompleteNow, 0
}

// 通報と、相手を避ける設定（S6）。

// ReportTarget は、通報の対象の種類。
type ReportTarget string

const (
	ReportOrder        ReportTarget = "order"
	ReportNegotiation  ReportTarget = "negotiation"
	ReportConversation ReportTarget = "conversation"
)

// Valid は決まった値かどうか。
func (t ReportTarget) Valid() bool {
	return t == ReportOrder || t == ReportNegotiation || t == ReportConversation
}

// ReportReasons は、通報の理由。
var ReportReasons = []string{"not_shipped", "not_as_described", "suspicious", "abusive", "other"}

// MaxReportNote は、通報のひとことの最大の文字数。
const MaxReportNote = 500

// Report は通報1件（運営が確認する記録）。
type Report struct {
	ID         uint64
	ReporterID uint64
	TargetType ReportTarget
	TargetID   uint64
	ReasonCode string
	Note       string
}

// NormalizeReport は、通報の内容を確かめて整える。だめなら画面に出す文を返す。
func NormalizeReport(r Report) (Report, string) {
	if !r.TargetType.Valid() || r.TargetID == 0 {
		return r, "報告する取引を選んでください"
	}
	ok := false
	for _, c := range ReportReasons {
		ok = ok || c == r.ReasonCode
	}
	if !ok {
		return r, "報告の理由を選んでください"
	}
	r.Note = strings.TrimSpace(r.Note)
	if utf8.RuneCountInString(r.Note) > MaxReportNote {
		return r, "ひとことは500文字以内で入力してください"
	}
	return r, ""
}

// ReportRepository は、通報と、相手を避ける設定の読み書き。
type ReportRepository interface {
	// Parties は、対象（取引・交渉・会話）の当事者。見つからなければ ErrNotFound。
	Parties(ctx context.Context, target ReportTarget, id uint64) (buyerID, sellerID uint64, err error)
	// Create は通報を記録する。blockUserID が 0 でなければ、その相手を避ける設定に入れ、
	// 2人の間で進行中の交渉があれば不成立にして双方を募集中に戻す（1トランザクション。
	// お知らせは「まとまりませんでした」と同じで、避けられたことは相手に伝えない）。
	Create(ctx context.Context, r Report, blockUserID uint64) (id uint64, err error)
}
