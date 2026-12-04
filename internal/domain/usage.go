package domain

import (
	"context"
	"time"
)

// AIUsageKind は、回数を数える AI の呼び出しの種類。
type AIUsageKind string

const (
	UsageAnalyzeItem AIUsageKind = "analyze_item" // 写真の読み取り（POST /items/analyze）
	UsageParseIntent AIUsageKind = "parse_intent" // 探しものの文章の読み取り（POST /intents/parse）
)

// AIUsageRepository は、AI の呼び出しの回数（1人・1種類・1日ごと）。
type AIUsageRepository interface {
	// Increment は、その日の回数を1つ増やして、増やしたあとの回数を返す（同時に呼ばれても数え落とさない）。
	Increment(ctx context.Context, userID uint64, kind AIUsageKind, day time.Time) (int, error)
}

// OverDailyLimit は、count 回目の呼び出しが1日の上限を超えるか。limit が 0 以下なら上限なし。
func OverDailyLimit(count, limit int) bool {
	return limit > 0 && count > limit
}

// UsageDay は、回数を数える「日」（UTC の日付）。
func UsageDay(now time.Time) time.Time {
	y, m, d := now.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// ErrAIDailyLimit は、AI を使う口（写真の読み取り・文章の読み取り）の1日の上限に達したとき。
var ErrAIDailyLimit = NewError(KindTooManyRequests, "ai_daily_limit", "今日の読み取りの回数の上限に達しました。明日もう一度お試しください")
