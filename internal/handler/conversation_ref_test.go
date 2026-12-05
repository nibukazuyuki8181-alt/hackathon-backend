package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

type refIntents struct {
	domain.IntentRepository
	intent domain.Intent
}

func (f *refIntents) Find(_ context.Context, id uint64) (domain.Intent, error) {
	if id != f.intent.ID {
		return domain.Intent{}, domain.ErrNotFound
	}
	return f.intent, nil
}
func (f *refIntents) ListByUser(context.Context, uint64) ([]domain.Intent, error) {
	return []domain.Intent{f.intent}, nil
}

// GET /items/{id}・GET /intents/{id}・GET /me/intents は、いま有効なやりとりを conversation_id で返す（なければ null。項目は必ずある）。
func TestDetail_ConversationID(t *testing.T) {
	conv := uint64(77)
	for _, c := range []struct {
		name string
		conv *uint64
		want any
	}{
		{"やりとりがある", &conv, float64(77)},
		{"やりとりがない", nil, nil},
	} {
		users := &memUsers{m: map[string]domain.User{}}
		u, _ := users.Create(context.Background(), domain.User{FirebaseUID: "v1", Email: "v1@example.com", DisplayName: "v"})
		min := uint32(3000)
		items := &photoItems{item: domain.ItemDetail{Item: domain.Item{ID: 21, OwnerID: u.ID, CategoryID: 106, Name: "充電器 65W", Condition: domain.ConditionGood,
			MinPrice: &min, NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, MatchedCount: 1}, ConversationID: c.conv}}
		intents := &refIntents{intent: domain.Intent{ID: 31, UserID: u.ID, OriginalText: "充電器がほしい", MaxPrice: 5000,
			NegotiationStyle: domain.StyleBalanced, Status: domain.IntentActive, ConversationID: c.conv}}
		h := NewRouter(Deps{Auth: fakeVerifier{}, Users: usecase.NewUserUsecase(users, nil), Storage: fakeStorage{}, RequireEmailVerified: true,
			Items:   usecase.NewItemUsecase(items, photoImages{}, photoCategories{}, 0, time.Now),
			Intents: usecase.NewIntentUsecase(intents, photoCategories{}, nil, 0, time.Now)})

		for _, path := range []string{"/items/21", "/intents/31"} {
			rec := do(h, http.MethodGet, path, "token-v1", "")
			var got map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
				t.Fatalf("%s %s: %d %s", c.name, path, rec.Code, rec.Body)
			}
			if v, ok := got["conversation_id"]; !ok || v != c.want {
				t.Errorf("%s %s: conversation_id = %#v (present %v), want %#v", c.name, path, v, ok, c.want)
			}
		}
		rec := do(h, http.MethodGet, "/me/intents", "token-v1", "")
		var list []map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 1 {
			t.Fatalf("%s list: %d %s", c.name, rec.Code, rec.Body)
		}
		if v, ok := list[0]["conversation_id"]; !ok || v != c.want {
			t.Errorf("%s list: conversation_id = %#v, want %#v", c.name, v, c.want)
		}
	}
}
