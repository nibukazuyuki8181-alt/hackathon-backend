package usecase

import (
	"context"
	"log/slog"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// VoiceUsecase は、音声入力の書き起こし。録音も、書き起こした文章も保存しない（ログにも出さない）。
type VoiceUsecase struct {
	ai domain.VoiceTranscriber

	usage      domain.AIUsageRepository // nil なら回数を数えない
	dailyLimit int                      // 1人が1日に書き起こせる回数（0 以下なら上限なし）
	now        func() time.Time
}

// NewVoiceUsecase を作る。
func NewVoiceUsecase(ai domain.VoiceTranscriber) *VoiceUsecase {
	return &VoiceUsecase{ai: ai, now: time.Now}
}

// WithDailyLimit は、1人あたりの1日の書き起こしの回数に上限を付ける（AI_DAILY_LIMIT。写真・文章の読み取りとは別に数える）。
func (u *VoiceUsecase) WithDailyLimit(usage domain.AIUsageRepository, limit int, now func() time.Time) *VoiceUsecase {
	u.usage, u.dailyLimit, u.now = usage, limit, now
	return u
}

var (
	errInvalidAudio     = domain.NewError(domain.KindBadRequest, "invalid_audio", "音声を読み込めませんでした。もう一度録音してください")
	errAudioTooLarge    = domain.NewError(domain.KindBadRequest, "audio_too_large", "録音が長すぎます（2MBまで）。短く区切って話してください")
	errNoSpeech         = domain.NewError(domain.KindUnprocessable, "no_speech", "聞き取れませんでした。もう一度、はっきり話してください")
	errTranscribeFailed = domain.NewError(domain.KindUnavailable, "transcribe_failed", "音声を文字にできませんでした。文字で入力するか、時間をおいてもう一度お試しください")
)

// ErrAudioTooLarge は、録音が大きすぎるとき（handler が、本文を読み切る前に断るのにも使う）。
func ErrAudioTooLarge() error { return errAudioTooLarge }

// ErrInvalidAudio は、録音が送られていない・読めないとき。
func ErrInvalidAudio() error { return errInvalidAudio }

// Transcribe は、録音（contentType は送られてきたままの Content-Type）で話された言葉を文字にして返す。
// 前後の空白を除き、500文字で切る。聞き取れる言葉がなければ 422 no_speech。
func (u *VoiceUsecase) Transcribe(ctx context.Context, user domain.User, contentType string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", errInvalidAudio
	}
	if len(data) > domain.MaxVoiceBytes {
		return "", errAudioTooLarge
	}
	mimeType, ok := domain.AudioMimeType(contentType, data)
	if !ok {
		return "", errInvalidAudio
	}

	// 入力を確かめたあと、Gemini を呼ぶ前に数える
	switch err := checkAIUsage(ctx, u.usage, user.ID, domain.UsageTranscribeVoice, u.dailyLimit, u.now); {
	case err == domain.ErrAIDailyLimit:
		return "", domain.ErrVoiceDailyLimit
	case err != nil:
		return "", err
	}

	raw, err := u.ai.TranscribeVoice(ctx, domain.VoiceInput{MimeType: mimeType, Data: data})
	if err != nil {
		// ログには、失敗の理由と大きさ・種類だけを出す（録音と文章は出さない）
		slog.ErrorContext(ctx, "transcribe failed", "user_id", user.ID, "mime_type", mimeType, "bytes", len(data), "error", err)
		return "", errTranscribeFailed
	}
	text := domain.NormalizeVoiceText(raw)
	if text == "" {
		return "", errNoSpeech
	}
	return text, nil
}
