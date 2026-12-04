package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

// fakeVerifier は "token-<uid>" を正しいトークンとして扱う。
type fakeVerifier struct{}

func (fakeVerifier) VerifyIDToken(_ context.Context, token string) (domain.AuthIdentity, error) {
	uid, ok := strings.CutPrefix(token, "token-")
	if !ok {
		return domain.AuthIdentity{}, errors.New("invalid token")
	}
	// 「v」で始まる人は、メールアドレスの確認が済んでいる
	return domain.AuthIdentity{FirebaseUID: uid, Email: uid + "@example.com", EmailVerified: strings.HasPrefix(uid, "v")}, nil
}

type memUsers struct {
	m map[string]domain.User
	// もらった評価（公開されたもの）
	ratingAvg float64
	received  []domain.ReceivedRating
}

func (f *memUsers) FindByFirebaseUID(_ context.Context, uid string) (domain.User, error) {
	u, ok := f.m[uid]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (f *memUsers) Create(_ context.Context, u domain.User) (domain.User, error) {
	u.ID = uint64(len(f.m) + 1)
	f.m[u.FirebaseUID] = u
	return u, nil
}

func (f *memUsers) SetDemo(context.Context, uint64, bool) error              { return nil }
func (f *memUsers) SetEmailNotify(context.Context, uint64, bool) error       { return nil }
func (f *memUsers) SetNotifyLang(context.Context, uint64, domain.Lang) error { return nil }
func (f *memUsers) SetPersonal(context.Context, uint64, domain.Personal) error {
	return nil
}
func (f *memUsers) FindByID(context.Context, uint64) (domain.User, error) {
	return domain.User{}, domain.ErrNotFound
}
func (f *memUsers) UpdateProfile(context.Context, uint64, *string, *string, *string) error {
	return nil
}
func (f *memUsers) CompletedTrades(context.Context, uint64) (int, error) { return 0, nil }
func (f *memUsers) RatingSummary(context.Context, uint64, time.Time) (float64, int, error) {
	return f.ratingAvg, len(f.received), nil
}
func (f *memUsers) ReceivedRatings(context.Context, uint64, time.Time, int) ([]domain.ReceivedRating, error) {
	return f.received, nil
}

func newTestRouter() http.Handler {
	return NewRouter(Deps{
		Auth:  fakeVerifier{},
		Users: usecase.NewUserUsecase(&memUsers{m: map[string]domain.User{}}, nil),
	})
}

func do(h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestMe_RequiresLogin(t *testing.T) {
	h := newTestRouter()
	for _, token := range []string{"", "broken"} {
		rec := do(h, http.MethodGet, "/me", token, "")
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("token %q: status = %d, want 401", token, rec.Code)
		}
	}
}

func TestMe_RegisterThenGet(t *testing.T) {
	h := newTestRouter()

	if rec := do(h, http.MethodGet, "/me", "token-u1", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("before register: status = %d, want 404", rec.Code)
	}
	if rec := do(h, http.MethodPost, "/me", "token-u1", `{"display_name":"たろう"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("register without terms: status = %d", rec.Code)
	}
	rec := do(h, http.MethodPost, "/me", "token-u1", regBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("register: status = %d body=%s", rec.Code, rec.Body)
	}
	rec = do(h, http.MethodGet, "/me", "token-u1", "")
	var me meResponse
	if err := json.NewDecoder(rec.Body).Decode(&me); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("get: %d %v", rec.Code, err)
	}
	if me.DisplayName != "たろう" || me.Email != "u1@example.com" || me.Role != "user" || me.FamilyName != "山田" || me.BirthDate != "2004-04-01" || me.TermsAgreedAt == nil {
		t.Errorf("me = %+v", me)
	}
}

const regBody = `{"display_name":"たろう","family_name":"山田","given_name":"太郎","family_kana":"ヤマダ","given_kana":"タロウ",
	"birth_date":"2004-04-01","agree_terms":true,"email_notify":true}`

func TestRequireVerifiedEmail(t *testing.T) {
	h := NewRouter(Deps{
		Auth:                 fakeVerifier{},
		Users:                usecase.NewUserUsecase(&memUsers{m: map[string]domain.User{}}, nil),
		RequireEmailVerified: true,
	})
	// 会員登録（POST /me）は、確認の前でもできる
	for _, tok := range []string{"token-u2", "token-v2"} {
		if rec := do(h, http.MethodPost, "/me", tok, regBody); rec.Code != http.StatusOK {
			t.Fatalf("%s register: %d %s", tok, rec.Code, rec.Body)
		}
	}
	// アプリの機能は、確認が済んでいないと 403
	if rec := do(h, http.MethodPatch, "/me", "token-u2", `{"bio":"x"}`); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "email_not_verified") {
		t.Errorf("unverified: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, http.MethodPatch, "/me", "token-v2", `{"bio":"x"}`); rec.Code == http.StatusForbidden {
		t.Errorf("verified should pass: %d %s", rec.Code, rec.Body)
	}
}

func TestMe_RegisterValidation(t *testing.T) {
	h := newTestRouter()
	for _, body := range []string{`{"display_name":""}`, `not json`, `{"display_name":"a","role":"admin"}`} {
		rec := do(h, http.MethodPost, "/me", "token-u1", body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", body, rec.Code)
		}
		var e errorBody
		if err := json.NewDecoder(rec.Body).Decode(&e); err != nil || e.Message == "" {
			t.Errorf("body %s: error body = %+v %v", body, e, err)
		}
	}
}
