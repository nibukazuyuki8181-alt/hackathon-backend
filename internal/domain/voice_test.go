package domain

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestAudioMimeType(t *testing.T) {
	mp4 := append([]byte{0, 0, 0, 0x1c}, []byte("ftypM4A \x00\x00\x00\x00")...)
	webm := []byte{0x1A, 0x45, 0xDF, 0xA3, 0x9F}
	wav := []byte("RIFF\x24\x00\x00\x00WAVEfmt ")
	cases := []struct {
		name, contentType string
		data              []byte
		want              string
		ok                bool
	}{
		{"iPhone Safari", "audio/mp4", mp4, "audio/mp4", true},
		{"Chrome は codecs を付ける", "audio/webm;codecs=opus", webm, "audio/webm", true},
		{"空白と大文字", "Audio/WebM; codecs=opus", webm, "audio/webm", true},
		{"mp4 の codecs", "audio/mp4; codecs=mp4a.40.2", mp4, "audio/mp4", true},
		{"m4a は mp4 として渡す", "audio/m4a", mp4, "audio/mp4", true},
		{"x-m4a", "audio/x-m4a", mp4, "audio/mp4", true},
		{"aac", "audio/aac", []byte{0xFF, 0xF1}, "audio/aac", true},
		{"ogg", "audio/ogg; codecs=opus", []byte("OggS"), "audio/ogg", true},
		{"wav", "audio/wav", wav, "audio/wav", true},
		{"mpeg", "audio/mpeg", []byte("ID3"), "audio/mpeg", true},
		{"種類なしは中身で判定（mp4）", "", mp4, "audio/mp4", true},
		{"octet-stream は中身で判定（webm）", "application/octet-stream", webm, "audio/webm", true},
		{"中身で判定（ogg）", "", []byte("OggS\x00\x02"), "audio/ogg", true},
		{"中身で判定（wav）", "", wav, "audio/wav", true},
		{"中身で判定（ID3 付きの mp3）", "", []byte("ID3\x04\x00"), "audio/mpeg", true},
		{"中身で判定（mp3 のフレーム）", "", []byte{0xFF, 0xFB, 0x90, 0x00}, "audio/mpeg", true},
		{"中身で判定（ADTS の aac）", "", []byte{0xFF, 0xF1, 0x50, 0x80}, "audio/aac", true},
		{"種類なしで中身も音声でない", "", []byte("hello world!"), "", false},
		{"種類なしで空", "", nil, "", false},
		{"写真", "image/jpeg", mp4, "", false},
		{"動画", "video/mp4", mp4, "", false},
		{"文章", "text/plain", []byte("OggS"), "", false},
		{"知らない音声", "audio/flac", []byte("fLaC"), "", false},
	}
	for _, c := range cases {
		got, ok := AudioMimeType(c.contentType, c.data)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: AudioMimeType(%q) = %q, %v; want %q, %v", c.name, c.contentType, got, ok, c.want, c.ok)
		}
	}
}

func TestNormalizeVoiceText(t *testing.T) {
	if got := NormalizeVoiceText("  \n Ankerの充電器がほしい。\n "); got != "Ankerの充電器がほしい。" {
		t.Errorf("trim: %q", got)
	}
	if got := NormalizeVoiceText(" \n\t "); got != "" {
		t.Errorf("blank: %q", got)
	}
	long := NormalizeVoiceText(strings.Repeat("あ", 600))
	if n := utf8.RuneCountInString(long); n != MaxVoiceTextLength {
		t.Errorf("long text: %d runes, want %d", n, MaxVoiceTextLength)
	}
}
