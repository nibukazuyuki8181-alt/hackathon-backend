package handler

import (
	"errors"
	"io"
	"net/http"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

type voiceHandler struct {
	voice *usecase.VoiceUsecase
}

// transcribe は multipart/form-data の file（録音）を受け取り、話された言葉を文字にして返す。録音は保存しない。
func (h *voiceHandler) transcribe(w http.ResponseWriter, r *http.Request) {
	// 本文は、録音の上限＋multipart の区切りの分だけ読む。録音はメモリの上だけで扱う（一時ファイルを作らない）
	r.Body = http.MaxBytesReader(w, r.Body, domain.MaxVoiceBytes+(64<<10))
	if err := r.ParseMultipartForm(domain.MaxVoiceBytes + (64 << 10)); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, r, usecase.ErrAudioTooLarge())
			return
		}
		writeError(w, r, usecase.ErrInvalidAudio())
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	f, fh, err := r.FormFile("file")
	if err != nil {
		writeError(w, r, usecase.ErrInvalidAudio())
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		writeError(w, r, usecase.ErrInvalidAudio())
		return
	}
	text, err := h.voice.Transcribe(r.Context(), userFrom(r.Context()), fh.Header.Get("Content-Type"), data)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": text})
}
