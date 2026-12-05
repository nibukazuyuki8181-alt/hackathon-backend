package gemini

import (
	"context"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/prompts"
)

// TranscribePromptVersion は、音声の書き起こしのプロンプトの版。
const TranscribePromptVersion = "transcribe_voice.v2"

var transcribeSystem = mustPrompt(TranscribePromptVersion)

// mustPrompt は、埋め込んだプロンプト（差し込む項目のないもの）を読む。
func mustPrompt(version string) string {
	b, err := prompts.FS.ReadFile(version + ".txt")
	if err != nil {
		panic(err)
	}
	return string(b)
}

// TranscribeVoice は、録音（inlineData）で話された言葉を、そのまま文字にする。聞き取れる言葉がなければ空文字。
// 録音も、書き起こした文章も、ログに出さない。
// 出力の形（JSON Schema）は指定せず、書き起こした文だけを書かせて parseVoiceText で読む（形を指定すると、返事が遅くなることが多かった）。
// 人の声がないときは、決まった印（[NO_SPEECH]）だけを書かせる（無音の録音から、ありそうな言葉を作らせないため）。
func (c *Client) TranscribeVoice(ctx context.Context, in domain.VoiceInput) (string, error) {
	parts := []part{
		textPart("書き起こす音声:"),
		inlinePart(in.MimeType, in.Data),
	}
	// 対話型の呼び出し（返事が遅ければ、もう1つ並べて出す。合計 20 秒で打ち切る）
	text, err := c.generateInteractivePlain(ctx, transcribeSystem, parts)
	if err != nil {
		return "", err
	}
	return parseVoiceText(text), nil
}
