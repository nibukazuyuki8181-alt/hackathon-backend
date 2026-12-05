package domain

import (
	"bytes"
	"context"
	"mime"
	"strings"
)

const (
	// MaxVoiceBytes は、音声入力で受け付ける録音の大きさの上限。
	MaxVoiceBytes = 2 << 20
	// MaxVoiceTextLength は、書き起こした文章の最大の文字数（超えた分は切る）。
	MaxVoiceTextLength = 500
)

// VoiceInput は、書き起こしに渡す録音。保存しない。
type VoiceInput struct {
	MimeType string // AudioMimeType で決めた種類（audio/mp4 など。codecs などのパラメータは付けない）
	Data     []byte
}

// VoiceTranscriber は、録音を文字にする（Gemini）。
type VoiceTranscriber interface {
	// TranscribeVoice は、話された言葉をそのまま返す。聞き取れる言葉がなければ空文字。
	TranscribeVoice(ctx context.Context, in VoiceInput) (string, error)
}

// audioTypes は、受け付ける Content-Type と、Gemini に渡す種類。
var audioTypes = map[string]string{
	"audio/mp4":   "audio/mp4", // iPhone の Safari の MediaRecorder
	"audio/m4a":   "audio/mp4",
	"audio/x-m4a": "audio/mp4",
	"audio/aac":   "audio/aac",
	"audio/webm":  "audio/webm", // Chrome の MediaRecorder（audio/webm;codecs=opus）
	"audio/ogg":   "audio/ogg",
	"audio/wav":   "audio/wav",
	"audio/x-wav": "audio/wav",
	"audio/wave":  "audio/wav",
	"audio/mpeg":  "audio/mpeg",
	"audio/mp3":   "audio/mpeg",
}

// AudioMimeType は、録音の Content-Type（「;codecs=opus」などが付いていてもよい）から、Gemini に渡す種類を決める。
// Content-Type が空か application/octet-stream のときは、中身の先頭で判定する。受け付けない種類なら ok=false。
func AudioMimeType(contentType string, data []byte) (mimeType string, ok bool) {
	base := strings.ToLower(strings.TrimSpace(contentType))
	if mt, _, err := mime.ParseMediaType(contentType); err == nil {
		base = mt
	} else if i := strings.IndexByte(base, ';'); i >= 0 {
		base = strings.TrimSpace(base[:i])
	}
	if base == "" || base == "application/octet-stream" {
		return sniffAudio(data)
	}
	mimeType, ok = audioTypes[base]
	return mimeType, ok
}

// sniffAudio は、中身の先頭のバイトから音声の種類を判定する。
func sniffAudio(b []byte) (string, bool) {
	switch {
	case len(b) >= 12 && bytes.Equal(b[4:8], []byte("ftyp")):
		return "audio/mp4", true
	case bytes.HasPrefix(b, []byte{0x1A, 0x45, 0xDF, 0xA3}): // EBML（WebM）
		return "audio/webm", true
	case bytes.HasPrefix(b, []byte("OggS")):
		return "audio/ogg", true
	case len(b) >= 12 && bytes.HasPrefix(b, []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WAVE")):
		return "audio/wav", true
	case bytes.HasPrefix(b, []byte("ID3")):
		return "audio/mpeg", true
	case len(b) >= 2 && b[0] == 0xFF && b[1]&0xF6 == 0xF0: // ADTS（layer が 00）
		return "audio/aac", true
	case len(b) >= 2 && b[0] == 0xFF && b[1]&0xE0 == 0xE0: // MP3 のフレーム
		return "audio/mpeg", true
	}
	return "", false
}

// NormalizeVoiceText は、書き起こした文章の前後の空白を除き、長すぎれば切る。AI の出力は、ここを通してから返す。
func NormalizeVoiceText(s string) string {
	return strings.TrimSpace(truncate(strings.TrimSpace(s), MaxVoiceTextLength))
}
