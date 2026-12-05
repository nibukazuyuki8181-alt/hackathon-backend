package gemini

import (
	"context"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/prompts"
)

// TranscribePromptVersion は、音声の書き起こしのプロンプトの版。
const TranscribePromptVersion = "transcribe_voice.v1"

var transcribeSystem = mustPrompt(TranscribePromptVersion)

// mustPrompt は、埋め込んだプロンプト（差し込む項目のないもの）を読む。
func mustPrompt(version string) string {
	b, err := prompts.FS.ReadFile(version + ".txt")
	if err != nil {
		panic(err)
	}
	return string(b)
}

// transcribeSchema は、出力の形。先に「人の声があるか」を答えさせる（無音の録音から、ありそうな言葉を作らせないため）。
var transcribeSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"has_speech": map[string]any{"type": "boolean"},
		"text":       map[string]any{"type": "string"},
	},
	"required":         []string{"has_speech", "text"},
	"propertyOrdering": []string{"has_speech", "text"},
}

// TranscribeVoice は、録音（inlineData）で話された言葉を、そのまま文字にする。聞き取れる言葉がなければ空文字。
// 録音も、書き起こした文章も、ログに出さない。
func (c *Client) TranscribeVoice(ctx context.Context, in domain.VoiceInput) (string, error) {
	parts := []part{
		textPart("書き起こす音声:"),
		inlinePart(in.MimeType, in.Data),
	}
	var out struct {
		HasSpeech bool   `json:"has_speech"`
		Text      string `json:"text"`
	}
	// 対話型の呼び出し（返事が遅ければ、もう1つ並べて出す。合計 20 秒で打ち切る）
	if err := c.generateInteractive(ctx, transcribeSystem, parts, transcribeSchema, &out); err != nil {
		return "", err
	}
	if !out.HasSpeech {
		return "", nil
	}
	return out.Text, nil
}
