package gemini

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// 録音は inlineData（mimeType と base64）で渡す。出力の形は指定せず、書き起こした文だけを書かせる。
func TestTranscribeVoice_Request(t *testing.T) {
	var body struct {
		SystemInstruction struct {
			Parts []struct{ Text string } `json:"parts"`
		} `json:"systemInstruction"`
		Contents []struct {
			Parts []struct {
				Text       string `json:"text"`
				InlineData *struct {
					MimeType string `json:"mimeType"`
					Data     string `json:"data"`
				} `json:"inlineData"`
			} `json:"parts"`
		} `json:"contents"`
		GenerationConfig struct {
			ResponseMimeType string         `json:"responseMimeType"`
			ResponseSchema   map[string]any `json:"responseSchema"`
			ThinkingConfig   map[string]any `json:"thinkingConfig"`
		} `json:"generationConfig"`
	}
	answer := " Ankerの充電器がほしい。\\n"
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"` + answer + `"}]}}]}`))
	}, time.Second)
	c.opts.ThinkingLevel = "low"

	audio := []byte{0x1A, 0x45, 0xDF, 0xA3, 0x00, 0xFF}
	got, err := c.TranscribeVoice(context.Background(), domain.VoiceInput{MimeType: "audio/webm", Data: audio})
	if err != nil || got != "Ankerの充電器がほしい。" {
		t.Fatalf("TranscribeVoice = %q, %v", got, err)
	}
	if len(body.Contents) != 1 || len(body.Contents[0].Parts) != 2 || body.Contents[0].Parts[1].InlineData == nil {
		t.Fatalf("contents = %+v", body.Contents)
	}
	in := body.Contents[0].Parts[1].InlineData
	if in.MimeType != "audio/webm" || in.Data != base64.StdEncoding.EncodeToString(audio) {
		t.Errorf("inlineData = %+v", in)
	}
	if len(body.SystemInstruction.Parts) != 1 || !strings.Contains(body.SystemInstruction.Parts[0].Text, "そのまま書き起こす") {
		t.Errorf("system prompt is missing")
	}
	g := body.GenerationConfig
	if g.ResponseMimeType != "" || g.ResponseSchema != nil || g.ThinkingConfig["thinkingLevel"] != "low" {
		t.Errorf("generationConfig = %+v (the output format must not be specified)", g)
	}
	if !strings.Contains(body.SystemInstruction.Parts[0].Text, "[NO_SPEECH]") {
		t.Errorf("system prompt does not tell the no-speech mark")
	}

	// 人の声がないときの印が書かれていたら、ほかに何か書かれていても空文字にする（無音の録音から作られた言葉を返さない）
	for _, a := range []string{"[NO_SPEECH]", "[NO_SPEECH]\\nこんにちは。", " [no_speech] "} {
		answer = a
		if got, err := c.TranscribeVoice(context.Background(), domain.VoiceInput{MimeType: "audio/webm", Data: audio}); err != nil || got != "" {
			t.Errorf("no speech %q: %q, %v", a, got, err)
		}
	}
}
