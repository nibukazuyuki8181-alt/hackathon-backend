package usecase

import (
	"context"
	"log/slog"
	"time"
	"unicode/utf8"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// HelpUsecase は、使い方の質問に答える。質問も答えも保存しない（ログにも出さない）。
type HelpUsecase struct {
	ai domain.HelpAnswerer

	usage      domain.AIUsageRepository // nil なら回数を数えない
	dailyLimit int                      // 1人が1日に質問できる回数（0 以下なら上限なし）
	now        func() time.Time
}

// NewHelpUsecase を作る。
func NewHelpUsecase(ai domain.HelpAnswerer) *HelpUsecase {
	return &HelpUsecase{ai: ai, now: time.Now}
}

// WithDailyLimit は、1人あたりの1日の質問の回数に上限を付ける（AI_DAILY_LIMIT。写真・文章の読み取り、音声入力とは別に数える）。
func (u *HelpUsecase) WithDailyLimit(usage domain.AIUsageRepository, limit int, now func() time.Time) *HelpUsecase {
	u.usage, u.dailyLimit, u.now = usage, limit, now
	return u
}

var (
	errInvalidQuestion = domain.NewError(domain.KindBadRequest, "invalid_question", "質問は1〜300文字で書いてください")
	errHelpFailed      = domain.NewError(domain.KindUnavailable, "help_failed", "いまは答えられませんでした。使い方のページを見るか、時間をおいてもう一度お試しください")
)

// Ask は、使い方の質問に、文書をもとに答える。
// question は前後の空白を除いて 1〜300 文字。history は新しい6件だけ使い、各本文は600文字で切る。lang は en のほかは ja。
func (u *HelpUsecase) Ask(ctx context.Context, user domain.User, question string, history []domain.HelpTurn, lang string) (domain.HelpAnswer, error) {
	q, ok := domain.NormalizeHelpQuestion(question)
	if !ok {
		return domain.HelpAnswer{}, errInvalidQuestion
	}
	in := domain.HelpInput{Question: q, History: domain.NormalizeHelpHistory(history), Lang: domain.HelpLang(lang)}

	// 入力を確かめたあと、Gemini を呼ぶ前に数える
	switch err := checkAIUsage(ctx, u.usage, user.ID, domain.UsageHelpAsk, u.dailyLimit, u.now); {
	case err == domain.ErrAIDailyLimit:
		return domain.HelpAnswer{}, domain.ErrHelpDailyLimit
	case err != nil:
		return domain.HelpAnswer{}, err
	}

	raw, err := u.ai.AnswerHelp(ctx, in)
	if err != nil {
		// ログには、失敗の理由と長さだけを出す（質問と答えは出さない）
		slog.ErrorContext(ctx, "help ask failed", "user_id", user.ID, "question_runes", utf8.RuneCountInString(q), "history", len(in.History), "lang", string(in.Lang), "error", err)
		return domain.HelpAnswer{}, errHelpFailed
	}
	return domain.NormalizeHelpAnswer(raw, in.Lang), nil
}
