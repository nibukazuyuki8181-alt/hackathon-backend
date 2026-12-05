package usecase

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

type fakeTranscriber struct {
	text  string
	err   error
	got   domain.VoiceInput
	calls int
}

func (f *fakeTranscriber) TranscribeVoice(_ context.Context, in domain.VoiceInput) (string, error) {
	f.got = in
	f.calls++
	return f.text, f.err
}

var (
	voiceMP4  = append([]byte{0, 0, 0, 0x1c}, []byte("ftypM4A \x00\x00\x00\x00audio")...)
	voiceWebM = []byte{0x1A, 0x45, 0xDF, 0xA3, 0x9F, 0x42}
)

func TestTranscribe(t *testing.T) {
	cases := []struct {
		name        string
		contentType string
		data        []byte
		aiText      string
		aiErr       error
		wantText    string
		wantCode    string
		wantKind    domain.ErrorKind
		wantMime    string // Gemini に渡す種類（呼ばないときは空）
	}{
		{name: "正常（iPhone Safari）", contentType: "audio/mp4", data: voiceMP4, aiText: "Ankerの充電器がほしい。", wantText: "Ankerの充電器がほしい。", wantMime: "audio/mp4"},
		{name: "codecs は Gemini に渡さない", contentType: "audio/webm;codecs=opus", data: voiceWebM, aiText: "こんにちは", wantText: "こんにちは", wantMime: "audio/webm"},
		{name: "種類なしは中身で判定", contentType: "", data: voiceWebM, aiText: "hello", wantText: "hello", wantMime: "audio/webm"},
		{name: "octet-stream は中身で判定", contentType: "application/octet-stream", data: voiceMP4, aiText: "hello", wantText: "hello", wantMime: "audio/mp4"},
		{name: "前後の空白を除く", contentType: "audio/mp4", data: voiceMP4, aiText: "  \n65Wの充電器 \n", wantText: "65Wの充電器", wantMime: "audio/mp4"},
		{name: "500文字で切る", contentType: "audio/mp4", data: voiceMP4, aiText: strings.Repeat("あ", 700), wantText: strings.Repeat("あ", 500), wantMime: "audio/mp4"},
		{name: "種類違い（写真）", contentType: "image/jpeg", data: voiceMP4, wantCode: "invalid_audio", wantKind: domain.KindBadRequest},
		{name: "種類違い（動画）", contentType: "video/mp4", data: voiceMP4, wantCode: "invalid_audio", wantKind: domain.KindBadRequest},
		{name: "種類なしで中身も音声でない", contentType: "", data: []byte("this is not audio"), wantCode: "invalid_audio", wantKind: domain.KindBadRequest},
		{name: "空", contentType: "audio/mp4", data: nil, wantCode: "invalid_audio", wantKind: domain.KindBadRequest},
		{name: "ちょうど2MBは通る", contentType: "audio/mp4", data: make([]byte, domain.MaxVoiceBytes), aiText: "はい", wantText: "はい", wantMime: "audio/mp4"},
		{name: "大きすぎ", contentType: "audio/mp4", data: make([]byte, domain.MaxVoiceBytes+1), wantCode: "audio_too_large", wantKind: domain.KindBadRequest},
		{name: "空の結果は no_speech", contentType: "audio/mp4", data: voiceMP4, aiText: "", wantCode: "no_speech", wantKind: domain.KindUnprocessable, wantMime: "audio/mp4"},
		{name: "空白だけの結果も no_speech", contentType: "audio/mp4", data: voiceMP4, aiText: " \n ", wantCode: "no_speech", wantKind: domain.KindUnprocessable, wantMime: "audio/mp4"},
		{name: "Gemini の混雑", contentType: "audio/mp4", data: voiceMP4, aiErr: domain.ErrAIBusy, wantCode: "transcribe_failed", wantKind: domain.KindUnavailable, wantMime: "audio/mp4"},
		{name: "Gemini の設定の誤り", contentType: "audio/mp4", data: voiceMP4, aiErr: domain.ErrAIConfig, wantCode: "transcribe_failed", wantKind: domain.KindUnavailable, wantMime: "audio/mp4"},
	}
	for _, c := range cases {
		ai := &fakeTranscriber{text: c.aiText, err: c.aiErr}
		got, err := NewVoiceUsecase(ai).Transcribe(context.Background(), domain.User{ID: 1}, c.contentType, c.data)
		if got != c.wantText || codeOf(err) != c.wantCode || kindOf(err) != c.wantKind {
			t.Errorf("%s: text = %d runes, err = %v; want %d runes, code %q", c.name, utf8.RuneCountInString(got), err, utf8.RuneCountInString(c.wantText), c.wantCode)
		}
		if (err == nil) != (c.wantCode == "") {
			t.Errorf("%s: err = %v", c.name, err)
		}
		if ai.got.MimeType != c.wantMime || (c.wantMime == "") != (ai.calls == 0) {
			t.Errorf("%s: mime type passed to Gemini = %q (calls %d), want %q", c.name, ai.got.MimeType, ai.calls, c.wantMime)
		}
	}
}

// 音声入力には、1人あたりの1日の上限がある（写真・文章の読み取りとは別に数える。日付が変わると戻る）。
func TestTranscribe_DailyLimit(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 5, 23, 0, 0, 0, time.UTC)
	usage := &memUsage{}
	ai := &fakeTranscriber{text: "はい"}
	uc := NewVoiceUsecase(ai).WithDailyLimit(usage, 2, func() time.Time { return now })
	alice, bob := domain.User{ID: 1}, domain.User{ID: 2}

	// ほかの種類の回数は、音声入力の枠に数えない
	for i := 0; i < 5; i++ {
		_, _ = usage.Increment(ctx, alice.ID, domain.UsageAnalyzeItem, domain.UsageDay(now))
	}
	// 入力の誤りは数えない（Gemini を呼ぶ前に断るので）
	if _, err := uc.Transcribe(ctx, alice, "image/png", voiceMP4); codeOf(err) != "invalid_audio" {
		t.Fatalf("bad input: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := uc.Transcribe(ctx, alice, "audio/mp4", voiceMP4); err != nil {
			t.Fatalf("transcribe %d: %v", i+1, err)
		}
	}
	_, err := uc.Transcribe(ctx, alice, "audio/mp4", voiceMP4)
	if codeOf(err) != "ai_daily_limit" || kindOf(err) != domain.KindTooManyRequests {
		t.Fatalf("third transcribe: %v", err)
	}
	if ai.calls != 2 {
		t.Errorf("Gemini must not be called over the limit: %d calls", ai.calls)
	}
	if _, err := uc.Transcribe(ctx, bob, "audio/mp4", voiceMP4); err != nil {
		t.Errorf("another user: %v", err)
	}
	// 日付（UTC）が変わると、また使える
	now = now.Add(2 * time.Hour)
	if _, err := uc.Transcribe(ctx, alice, "audio/mp4", voiceMP4); err != nil {
		t.Errorf("next day: %v", err)
	}
}
