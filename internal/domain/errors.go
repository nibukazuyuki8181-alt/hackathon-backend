package domain

import "errors"

// ErrorKind は、エラーの種類。handler が HTTP のステータスに変換する。
type ErrorKind int

const (
	KindBadRequest ErrorKind = iota + 1
	KindUnauthorized
	KindForbidden
	KindNotFound
	KindConflict
	// KindTooManyRequests は、回数の上限に達したとき（429）。
	KindTooManyRequests
	// KindUnavailable は、外部サービス（Gemini など）が使えないとき。
	KindUnavailable
)

// Error は、画面に出してよいエラー。Message はそのまま画面に出せる日本語にする。
type Error struct {
	Kind    ErrorKind
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// NewError は domain.Error を作る。
func NewError(kind ErrorKind, code, message string) *Error {
	return &Error{Kind: kind, Code: code, Message: message}
}

// ErrNotFound は、repository が「見つからない」を返すときに使う。
var ErrNotFound = errors.New("not found")

// ErrDuplicate は、repository が一意制約の違反を返すときに使う。
var ErrDuplicate = errors.New("duplicate")
