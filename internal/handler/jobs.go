package handler

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"google.golang.org/api/idtoken"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// JobRunner は jobs を budget の間だけ進める（worker.Runner）。
type JobRunner interface {
	RunFor(ctx context.Context, budget time.Duration) (int, error)
}

// TickConfig は /internal/tick と、画面の定期更新から jobs を進める設定。
type TickConfig struct {
	Runner     JobRunner
	Budget     time.Duration // tick 1回の上限
	UserBudget time.Duration // 画面の定期更新1回の上限
	// Audience と ServiceAccount は、Cloud Scheduler の OIDC トークンの検証に使う。
	// Audience が空なら、ローカル開発（AllowUnverified）のときだけ検証なしで通す。それ以外で値が抜けていれば、すべて断る。
	Audience        string
	ServiceAccount  string
	AllowUnverified bool
	// Sweep は、tick ごとに行う見回り（ベクトルがまだない出品・探しものを作る など）。nil なら何もしない。
	Sweep func(ctx context.Context) error
	// MailTest は、送信の設定を確かめるために、送信用のアドレス自身へ1通送る（Cloud Scheduler の証明が必要）。
	MailTest func(ctx context.Context) error
	// Seed は、テスト用アカウントの出品・探しものを入れ直す（Cloud Scheduler の証明が必要）。
	Seed func(ctx context.Context) (any, error)
	// Sample は、指定した会員に見本の出品と探しものを入れる（Cloud Scheduler の証明が必要。発表の準備用）。
	Sample func(ctx context.Context, email string) (any, error)
	// History は、指定した会員に取引の履歴の見本を入れる（Cloud Scheduler の証明が必要。発表の準備用）。
	History func(ctx context.Context, email string) (any, error)
}

// sample は、指定した会員への見本の投入。本文は {"email": "..."}。
func (c TickConfig) sample(w http.ResponseWriter, r *http.Request) {
	if !c.verify(r) || c.Sample == nil {
		writeError(w, r, errTickForbidden)
		return
	}
	var req struct {
		Email string `json:"email"`
	}
	if err := decodeJSON(w, r, &req); err != nil || req.Email == "" {
		writeError(w, r, domain.NewError(domain.KindBadRequest, "invalid_json", "入力の形式が正しくありません"))
		return
	}
	res, err := c.Sample(r.Context(), req.Email)
	if err != nil {
		slog.ErrorContext(r.Context(), "sample failed", "error", err)
		writeError(w, r, err)
		return
	}
	slog.InfoContext(r.Context(), "sample done", "result", res)
	writeJSON(w, http.StatusOK, res)
}

// history は、指定した会員への取引の履歴の見本の投入。本文は {"email": "..."}。
func (c TickConfig) history(w http.ResponseWriter, r *http.Request) {
	if !c.verify(r) || c.History == nil {
		writeError(w, r, errTickForbidden)
		return
	}
	var req struct {
		Email string `json:"email"`
	}
	if err := decodeJSON(w, r, &req); err != nil || req.Email == "" {
		writeError(w, r, domain.NewError(domain.KindBadRequest, "invalid_json", "入力の形式が正しくありません"))
		return
	}
	res, err := c.History(r.Context(), req.Email)
	if err != nil {
		slog.ErrorContext(r.Context(), "history failed", "error", err)
		writeError(w, r, err)
		return
	}
	slog.InfoContext(r.Context(), "history done", "result", res)
	writeJSON(w, http.StatusOK, res)
}

// seed は、デモ用データの入れ直し。
func (c TickConfig) seed(w http.ResponseWriter, r *http.Request) {
	if !c.verify(r) || c.Seed == nil {
		writeError(w, r, errTickForbidden)
		return
	}
	res, err := c.Seed(r.Context())
	if err != nil {
		slog.ErrorContext(r.Context(), "seed failed", "error", err)
		writeError(w, r, err)
		return
	}
	slog.InfoContext(r.Context(), "seed done", "result", res)
	writeJSON(w, http.StatusOK, res)
}

// mailTest は、送信の設定を確かめるための試しの送信。送り先は送信用のアドレス自身だけ。
func (c TickConfig) mailTest(w http.ResponseWriter, r *http.Request) {
	if !c.verify(r) || c.MailTest == nil {
		writeError(w, r, errTickForbidden)
		return
	}
	if err := c.MailTest(r.Context()); err != nil {
		slog.ErrorContext(r.Context(), "mail test failed", "error", err)
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

var errTickForbidden = domain.NewError(domain.KindUnauthorized, "unauthorized", "呼び出しを確認できませんでした")

// tick は Cloud Scheduler から1分ごとに呼ばれ、jobs（マッチング・交渉・メール）を進める。
func (c TickConfig) tick(w http.ResponseWriter, r *http.Request) {
	if !c.verify(r) {
		writeError(w, r, errTickForbidden)
		return
	}
	// 見回りは、呼び出し元の通信が切れても最後まで行う。失敗しても jobs は進める
	if c.Sweep != nil {
		if err := c.Sweep(context.WithoutCancel(r.Context())); err != nil {
			slog.ErrorContext(r.Context(), "tick sweep failed", "error", err)
		}
	}
	n, err := c.Runner.RunFor(r.Context(), c.Budget)
	if err != nil {
		writeError(w, r, err)
		return
	}
	slog.InfoContext(r.Context(), "tick", "jobs", n)
	writeJSON(w, http.StatusOK, map[string]int{"jobs": n})
}

// verify は、Cloud Scheduler のサービスアカウントが発行した OIDC トークンかを確かめる。
func (c TickConfig) verify(r *http.Request) bool {
	// 設定が抜けているときは閉じる。検証なしで通すのは、ローカル開発で audience を設定していないときだけ
	if c.Audience == "" {
		return c.AllowUnverified
	}
	if c.ServiceAccount == "" {
		return false
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return false
	}
	p, err := idtoken.Validate(r.Context(), token, c.Audience)
	if err != nil {
		slog.WarnContext(r.Context(), "tick token rejected", "error", err)
		return false
	}
	email, _ := p.Claims["email"].(string)
	verified, _ := p.Claims["email_verified"].(bool)
	return verified && email == c.ServiceAccount
}

// runForUser は、画面を開いている人の定期更新（数秒ごと）で jobs を少しだけ進める。
// tick を待たずに交渉が進むので、デモでも流れが止まらない。
// 途中で画面の通信が切れても、取り出した job は Runner が最後まで処理して結果を記録する（処理中のまま止めない）。
func (c TickConfig) runForUser(w http.ResponseWriter, r *http.Request) {
	n, err := c.Runner.RunFor(r.Context(), c.UserBudget)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"jobs": n})
}
