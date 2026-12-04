package handler

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// maxBodyBytes は、JSON のリクエストの大きさの上限。
const maxBodyBytes = 64 << 10

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

var statusOf = map[domain.ErrorKind]int{
	domain.KindBadRequest:      http.StatusBadRequest,
	domain.KindUnauthorized:    http.StatusUnauthorized,
	domain.KindForbidden:       http.StatusForbidden,
	domain.KindNotFound:        http.StatusNotFound,
	domain.KindConflict:        http.StatusConflict,
	domain.KindUnavailable:     http.StatusServiceUnavailable,
	domain.KindTooManyRequests: http.StatusTooManyRequests,
}

// writeError は、domain.Error ならその内容を、それ以外は中身を隠して 500 を返す。
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var de *domain.Error
	if errors.As(err, &de) {
		writeJSON(w, statusOf[de.Kind], errorBody{Code: de.Code, Message: de.Message})
		return
	}
	slog.ErrorContext(r.Context(), "internal error", "method", r.Method, "path", r.URL.Path, "error", err)
	writeJSON(w, http.StatusInternalServerError, errorBody{Code: "internal", Message: "うまく処理できませんでした。時間をおいてもう一度お試しください"})
}

// decodeJSON は、リクエストの JSON を読む。知らない項目や大きすぎる本文は受け付けない。
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return domain.NewError(domain.KindBadRequest, "invalid_json", "入力の形式が正しくありません")
	}
	return nil
}
