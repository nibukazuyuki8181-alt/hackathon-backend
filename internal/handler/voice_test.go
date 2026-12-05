package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

type voiceAI struct {
	text  string
	err   error
	got   domain.VoiceInput
	calls int
}

func (f *voiceAI) TranscribeVoice(_ context.Context, in domain.VoiceInput) (string, error) {
	f.got = in
	f.calls++
	return f.text, f.err
}

type voiceUsage struct{ n map[string]int }

func (m *voiceUsage) Increment(_ context.Context, userID uint64, kind domain.AIUsageKind, day time.Time) (int, error) {
	if m.n == nil {
		m.n = map[string]int{}
	}
	k := fmt.Sprintf("%d/%s/%s", userID, kind, day.Format("2006-01-02"))
	m.n[k]++
	return m.n[k], nil
}

// voiceRouter は、メールアドレスの確認が済んだ人（token-v1）がいるルーターを作る。limit は1日の回数の上限（0 なら上限なし）。
func voiceRouter(ai *voiceAI, limit int) http.Handler {
	users := &memUsers{m: map[string]domain.User{}}
	_, _ = users.Create(context.Background(), domain.User{FirebaseUID: "v1", Email: "v1@example.com", DisplayName: "v"})
	voice := usecase.NewVoiceUsecase(ai).WithDailyLimit(&voiceUsage{}, limit, time.Now)
	return NewRouter(Deps{Auth: fakeVerifier{}, Users: usecase.NewUserUsecase(users, nil), RequireEmailVerified: true, Voice: voice})
}

// postVoice は、multipart/form-data の field に録音を入れて送る。contentType が空なら、部分の Content-Type を付けない。
func postVoice(h http.Handler, token, field, contentType string, data []byte) *httptest.ResponseRecorder {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	hdr := textproto.MIMEHeader{}
	hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="voice"`, field))
	if contentType != "" {
		hdr.Set("Content-Type", contentType)
	}
	pw, _ := mw.CreatePart(hdr)
	_, _ = pw.Write(data)
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/voice/transcribe", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestTranscribeVoice(t *testing.T) {
	mp4 := append([]byte{0, 0, 0, 0x1c}, []byte("ftypM4A \x00\x00\x00\x00audio")...)
	webm := []byte{0x1A, 0x45, 0xDF, 0xA3, 0x9F, 0x42}
	cases := []struct {
		name        string
		field       string
		contentType string
		data        []byte
		aiText      string
		aiErr       error
		wantStatus  int
		wantCode    string
		wantText    string
		wantMime    string // Gemini に渡す種類（呼ばないときは空）
	}{
		{name: "正常（iPhone Safari の audio/mp4）", field: "file", contentType: "audio/mp4", data: mp4, aiText: " Ankerの充電器がほしい。\n", wantStatus: 200, wantText: "Ankerの充電器がほしい。", wantMime: "audio/mp4"},
		{name: "正常（Chrome の audio/webm;codecs=opus）", field: "file", contentType: "audio/webm;codecs=opus", data: webm, aiText: "こんにちは", wantStatus: 200, wantText: "こんにちは", wantMime: "audio/webm"},
		{name: "種類なしは中身で判定", field: "file", contentType: "", data: webm, aiText: "hello", wantStatus: 200, wantText: "hello", wantMime: "audio/webm"},
		{name: "octet-stream は中身で判定", field: "file", contentType: "application/octet-stream", data: mp4, aiText: "hello", wantStatus: 200, wantText: "hello", wantMime: "audio/mp4"},
		{name: "500文字で切る", field: "file", contentType: "audio/mp4", data: mp4, aiText: strings.Repeat("あ", 501), wantStatus: 200, wantText: strings.Repeat("あ", 500), wantMime: "audio/mp4"},
		{name: "種類違い", field: "file", contentType: "image/png", data: mp4, wantStatus: 400, wantCode: "invalid_audio"},
		{name: "種類なしで中身も音声でない", field: "file", contentType: "", data: []byte("not audio at all"), wantStatus: 400, wantCode: "invalid_audio"},
		{name: "空", field: "file", contentType: "audio/mp4", data: nil, wantStatus: 400, wantCode: "invalid_audio"},
		{name: "file がない", field: "audio", contentType: "audio/mp4", data: mp4, wantStatus: 400, wantCode: "invalid_audio"},
		{name: "大きすぎ（2MB を少し超える）", field: "file", contentType: "audio/mp4", data: make([]byte, domain.MaxVoiceBytes+1), wantStatus: 400, wantCode: "audio_too_large"},
		{name: "大きすぎ（本文を読み切る前に断る）", field: "file", contentType: "audio/mp4", data: make([]byte, 3<<20), wantStatus: 400, wantCode: "audio_too_large"},
		{name: "空の結果は no_speech", field: "file", contentType: "audio/mp4", data: mp4, aiText: "  ", wantStatus: 422, wantCode: "no_speech", wantMime: "audio/mp4"},
		{name: "Gemini の失敗", field: "file", contentType: "audio/mp4", data: mp4, aiErr: domain.ErrAIBusy, wantStatus: 503, wantCode: "transcribe_failed", wantMime: "audio/mp4"},
	}
	for _, c := range cases {
		ai := &voiceAI{text: c.aiText, err: c.aiErr}
		rec := postVoice(voiceRouter(ai, 0), "token-v1", c.field, c.contentType, c.data)
		var got map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		if rec.Code != c.wantStatus {
			t.Errorf("%s: status = %d, want %d", c.name, rec.Code, c.wantStatus)
			continue
		}
		if c.wantStatus == http.StatusOK {
			// 返り値は text だけ
			if len(got) != 1 || got["text"] != c.wantText {
				t.Errorf("%s: unexpected body (%d keys)", c.name, len(got))
			}
		} else if got["code"] != c.wantCode || got["message"] == "" || len(got) != 2 {
			t.Errorf("%s: body = %s, want code %q", c.name, rec.Body, c.wantCode)
		}
		if ai.got.MimeType != c.wantMime || (c.wantMime == "") != (ai.calls == 0) {
			t.Errorf("%s: mime type passed to Gemini = %q (calls %d), want %q", c.name, ai.got.MimeType, ai.calls, c.wantMime)
		}
	}
}

func TestTranscribeVoice_RequiresLogin(t *testing.T) {
	ai := &voiceAI{text: "はい"}
	h := voiceRouter(ai, 0)
	if rec := postVoice(h, "", "file", "audio/mp4", []byte("x")); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token: status = %d, want 401", rec.Code)
	}
	if rec := postVoice(h, "broken", "file", "audio/mp4", []byte("x")); rec.Code != http.StatusUnauthorized {
		t.Errorf("broken token: status = %d, want 401", rec.Code)
	}
	// multipart でない本文
	req := httptest.NewRequest(http.MethodPost, "/voice/transcribe", strings.NewReader(`{"file":"x"}`))
	req.Header.Set("Authorization", "Bearer token-v1")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_audio"`) {
		t.Errorf("not multipart: %d %s", rec.Code, rec.Body)
	}
	if ai.calls != 0 {
		t.Errorf("Gemini must not be called: %d calls", ai.calls)
	}
}

// 1日の回数の上限を超えると 429 ai_daily_limit（写真の読み取りと同じ status と code）。
func TestTranscribeVoice_DailyLimit(t *testing.T) {
	mp4 := append([]byte{0, 0, 0, 0x1c}, []byte("ftypM4A \x00\x00\x00\x00audio")...)
	ai := &voiceAI{text: "はい"}
	h := voiceRouter(ai, 2)
	for i := 0; i < 2; i++ {
		if rec := postVoice(h, "token-v1", "file", "audio/mp4", mp4); rec.Code != http.StatusOK {
			t.Fatalf("transcribe %d: %d %s", i+1, rec.Code, rec.Body)
		}
	}
	// 入力の誤りは数えない
	if rec := postVoice(h, "token-v1", "file", "image/png", mp4); rec.Code != http.StatusBadRequest {
		t.Errorf("bad input: %d", rec.Code)
	}
	rec := postVoice(h, "token-v1", "file", "audio/mp4", mp4)
	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), `"ai_daily_limit"`) {
		t.Errorf("over the limit: %d %s", rec.Code, rec.Body)
	}
	if ai.calls != 2 {
		t.Errorf("Gemini must not be called over the limit: %d calls", ai.calls)
	}
}
