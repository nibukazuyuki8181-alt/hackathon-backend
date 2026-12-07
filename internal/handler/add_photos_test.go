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

// 使わない口は、埋め込んだインターフェース（nil）のままにしておく。
type photoItems struct {
	domain.ItemRepository
	item domain.ItemDetail
}

func (f *photoItems) FindDetail(_ context.Context, id uint64) (domain.ItemDetail, error) {
	if id != f.item.ID {
		return domain.ItemDetail{}, domain.ErrNotFound
	}
	return f.item, nil
}
func (f *photoItems) AddImages(_ context.Context, _, owner uint64, ids []uint64, attrs *[]domain.Attribute, _ []string) error {
	for _, id := range ids {
		f.item.Images = append(f.item.Images, domain.ItemImage{ID: id, OwnerID: owner, ObjectName: "items/1/new.jpg", Kind: domain.ImageLabel})
	}
	if attrs != nil {
		f.item.Attributes = *attrs
	}
	return nil
}

type photoImages struct{ domain.ItemImageRepository }

func (photoImages) FindOwned(_ context.Context, owner uint64, ids []uint64) ([]domain.ItemImage, error) {
	out := make([]domain.ItemImage, 0, len(ids))
	for _, id := range ids {
		if id >= 900 {
			return nil, domain.ErrNotFound
		}
		out = append(out, domain.ItemImage{ID: id, OwnerID: owner, ObjectName: "items/1/new.jpg", Kind: domain.ImageLabel})
	}
	return out, nil
}
func (photoImages) SetRestriction(context.Context, uint64, []uint64, string, string) error {
	return nil
}

type photoCategories struct{}

func (photoCategories) List(context.Context) ([]domain.Category, error) {
	return []domain.Category{{ID: 106, Name: "充電器", AttributeKeys: []string{"brand", "model"}, Leaf: true}}, nil
}

type photoAI struct {
	domain.AIClient
	raw domain.RawAnalyzeResult
	err error
}

func (f *photoAI) AnalyzeItem(context.Context, domain.AnalyzeInput) (domain.RawAnalyzeResult, error) {
	return f.raw, f.err
}

func photoRouter(ai *photoAI, status domain.ItemStatus) (http.Handler, string) {
	users := &memUsers{m: map[string]domain.User{}}
	u, _ := users.Create(context.Background(), domain.User{FirebaseUID: "v1", Email: "v1@example.com", DisplayName: "v"})
	anker, src, min := "Anker", domain.SourceUser, uint32(3000)
	// status が negotiating のときは、募集中で、金額がまとまって購入を待っている人が1人いる出品にする（DB の状態は active のまま）
	matched := 0
	if status == domain.ItemNegotiating {
		status, matched = domain.ItemActive, 1
	}
	items := &photoItems{item: domain.ItemDetail{Item: domain.Item{ID: 21, OwnerID: u.ID, CategoryID: 106, Name: "充電器 65W", Condition: domain.ConditionGood,
		MinPrice: &min, NegotiationStyle: domain.StyleBalanced, Status: status, AcceptOffers: true, HasRequest: true, MatchedCount: matched},
		Attributes: []domain.Attribute{{Key: "brand", Value: &anker, Status: domain.StatusUserConfirmed, Source: &src}, {Key: "model", Status: domain.StatusUnknown}}}}
	analyze := usecase.NewAnalyzeUsecase(photoImages{}, fakeStorage{}, photoCategories{}, ai).WithItems(items)
	h := NewRouter(Deps{Auth: fakeVerifier{}, Users: usecase.NewUserUsecase(users, nil), Storage: fakeStorage{}, RequireEmailVerified: true,
		Analyze: analyze, Items: usecase.NewItemUsecase(items, photoImages{}, photoCategories{}, 0, time.Now)})
	return h, "token-v1"
}

// POST /items/{id}/images の返り値の形（フロントエンドとの約束）。
func TestAddItemImages_ResponseShape(t *testing.T) {
	ai := &photoAI{raw: domain.RawAnalyzeResult{CategoryName: "充電器", Name: "別の名前", Condition: "new", RestrictionCode: "none", RestrictionCertainty: "clear",
		Attributes: []domain.RawAttribute{{Key: "brand", Value: "Belkin", Status: "observed", Source: "photo"}, {Key: "model", Value: "A1651", Status: "observed", Source: "photo"}}}}
	h, token := photoRouter(ai, domain.ItemActive)
	rec := do(h, http.MethodPost, "/items/21/images", token, `{"image_ids":["31"]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", rec.Code, rec.Body)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || got["analyzed"] != true {
		t.Errorf("keys = %s", rec.Body)
	}
	// filled は、今回確認済みになった項目のキー
	if filled := got["filled"].([]any); len(filled) != 1 || filled[0] != "model" {
		t.Errorf("filled = %v", got["filled"])
	}
	conflicts := got["conflicts"].([]any)
	if c := conflicts[0].(map[string]any); len(conflicts) != 1 || len(c) != 3 || c["key"] != "brand" || c["current"] != "Anker" || c["photo"] != "Belkin" {
		t.Errorf("conflicts = %v", conflicts)
	}
	// item は GET /items/{id} と同じ形。商品名・状態・金額は、読み取りの結果で変わらない
	item := got["item"].(map[string]any)
	if item["id"] != 21.0 || item["name"] != "充電器 65W" || item["condition"] != "good" || item["min_price"] != 3000.0 || len(item["images"].([]any)) != 1 {
		t.Errorf("item = %v", item)
	}
	var same map[string]any
	_ = json.Unmarshal(do(h, http.MethodGet, "/items/21", token, "").Body.Bytes(), &same)
	if len(same) != len(item) {
		t.Errorf("item must have the same shape as GET /items/{id}: %d keys vs %d", len(item), len(same))
	}
	for k := range same {
		if _, ok := item[k]; !ok {
			t.Errorf("item is missing %q", k)
		}
	}

	// 読み取れなかったとき: 写真は足して 200、analyzed は false、filled と conflicts は空の並び
	h, token = photoRouter(&photoAI{err: domain.ErrAIBusy}, domain.ItemActive)
	rec = do(h, http.MethodPost, "/items/21/images", token, `{"image_ids":["31","32"]}`)
	var failed map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &failed)
	if rec.Code != http.StatusOK || failed["analyzed"] != false || len(failed["filled"].([]any)) != 0 || len(failed["conflicts"].([]any)) != 0 ||
		len(failed["item"].(map[string]any)["images"].([]any)) != 2 {
		t.Errorf("analyze failure = %d %s", rec.Code, rec.Body)
	}
}

func TestAddItemImages_Errors(t *testing.T) {
	code := func(rec interface{ Result() *http.Response }, body []byte) string {
		var e struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(body, &e)
		return e.Code
	}
	cases := []struct {
		name   string
		status domain.ItemStatus
		path   string
		body   string
		ai     *photoAI
		want   int
		code   string
	}{
		{"まとまって購入者を待っている", domain.ItemNegotiating, "/items/21/images", `{"image_ids":["31"]}`, &photoAI{}, http.StatusConflict, "negotiating"},
		{"売れた", domain.ItemSold, "/items/21/images", `{"image_ids":["31"]}`, &photoAI{}, http.StatusConflict, "item_unavailable"},
		{"ない出品", domain.ItemActive, "/items/999/images", `{"image_ids":["31"]}`, &photoAI{}, http.StatusNotFound, "not_found"},
		{"1回に9枚", domain.ItemActive, "/items/21/images", `{"image_ids":["1","2","3","4","5","6","7","8","9"]}`, &photoAI{}, http.StatusBadRequest, "too_many_images"},
		{"ない写真", domain.ItemActive, "/items/21/images", `{"image_ids":["901"]}`, &photoAI{}, http.StatusBadRequest, "invalid_images"},
		{"数字でない ID", domain.ItemActive, "/items/21/images", `{"image_ids":["abc"]}`, &photoAI{}, http.StatusBadRequest, "invalid_images"},
		{"出品できないもの", domain.ItemActive, "/items/21/images", `{"image_ids":["31"]}`,
			&photoAI{raw: domain.RawAnalyzeResult{CategoryName: "充電器", RestrictionCode: "medicine", RestrictionCertainty: "clear"}}, http.StatusUnprocessableEntity, "prohibited_item"},
	}
	for _, c := range cases {
		h, token := photoRouter(c.ai, c.status)
		rec := do(h, http.MethodPost, c.path, token, c.body)
		if got := code(rec, rec.Body.Bytes()); rec.Code != c.want || got != c.code {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
		if c.code == "prohibited_item" {
			var body struct {
				Restriction map[string]string `json:"restriction"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			if body.Restriction["level"] != "block" || body.Restriction["code"] != "medicine" {
				t.Errorf("restriction = %v", body.Restriction)
			}
		}
	}
	h, _ := photoRouter(&photoAI{}, domain.ItemActive)
	if rec := do(h, http.MethodPost, "/items/21/images", "", `{"image_ids":["31"]}`); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token: %d", rec.Code)
	}
}

// 金額を相談中（交渉が running）の相手しかいない出品には、写真を足せる。status は表示用の negotiating で返る。
func TestAddItemImages_AllowedWhileRunning(t *testing.T) {
	ai := &photoAI{raw: domain.RawAnalyzeResult{CategoryName: "充電器", RestrictionCode: "none", RestrictionCertainty: "clear",
		Attributes: []domain.RawAttribute{{Key: "model", Value: "A1651", Status: "observed", Source: "photo"}}}}
	users := &memUsers{m: map[string]domain.User{}}
	u, _ := users.Create(context.Background(), domain.User{FirebaseUID: "v1", Email: "v1@example.com", DisplayName: "v"})
	min := uint32(3000)
	items := &photoItems{item: domain.ItemDetail{Item: domain.Item{ID: 21, OwnerID: u.ID, CategoryID: 106, Name: "充電器 65W", Condition: domain.ConditionGood,
		MinPrice: &min, NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, NegotiatingCount: 2}, NegotiationStatus: domain.NegRunning,
		Attributes: []domain.Attribute{{Key: "model", Status: domain.StatusUnknown}}}}
	h := NewRouter(Deps{Auth: fakeVerifier{}, Users: usecase.NewUserUsecase(users, nil), Storage: fakeStorage{}, RequireEmailVerified: true,
		Analyze: usecase.NewAnalyzeUsecase(photoImages{}, fakeStorage{}, photoCategories{}, ai).WithItems(items),
		Items:   usecase.NewItemUsecase(items, photoImages{}, photoCategories{}, 0, time.Now)})
	rec := do(h, http.MethodPost, "/items/21/images", "token-v1", `{"image_ids":["31"]}`)
	var got map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || got["analyzed"] != true || len(got["filled"].([]any)) != 1 || got["item"].(map[string]any)["status"] != "negotiating" ||
		got["item"].(map[string]any)["negotiating_count"] != 2.0 || got["item"].(map[string]any)["matched_count"] != 0.0 {
		t.Errorf("running = %d %s", rec.Code, rec.Body)
	}
}

// POST /items/analyze は、説明文の下書き（generated_description）を返す。出せない文のときは空文字。
func TestAnalyzeItem_GeneratedDescription(t *testing.T) {
	draft := "Anker の充電器です。色は白で、写真では目立つ傷は見当たりません。"
	cases := []struct {
		name string
		raw  domain.RawAnalyzeResult
		want string
	}{
		{"下書きを返す", domain.RawAnalyzeResult{CategoryName: "充電器", Name: "Anker 充電器", Condition: "good", RestrictionCode: "none", RestrictionCertainty: "clear", Description: draft}, draft},
		{"返品に応じない記載は空", domain.RawAnalyzeResult{CategoryName: "充電器", Name: "Anker 充電器", Condition: "good", RestrictionCode: "none", RestrictionCertainty: "clear", Description: draft + "ノークレーム・ノーリターンで。"}, ""},
		{"出品できないものは空", domain.RawAnalyzeResult{CategoryName: "充電器", Name: "たばこ", Condition: "good", RestrictionCode: "tobacco", RestrictionCertainty: "clear", Description: draft}, ""},
	}
	for _, c := range cases {
		h, token := photoRouter(&photoAI{raw: c.raw}, domain.ItemActive)
		rec := do(h, http.MethodPost, "/items/analyze", token, `{"image_ids":["31"],"description":""}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d %s", c.name, rec.Code, rec.Body)
		}
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if v, ok := got["generated_description"].(string); !ok || v != c.want {
			t.Errorf("%s: generated_description = %#v, want %q", c.name, got["generated_description"], c.want)
		}
	}
}

// POST /items/analyze は、出品の対話で聞く項目（questions）を返す。傷や汚れが分からなければ、必ず要る項目として選択肢つきで最初に聞く。
func TestAnalyzeItem_Questions(t *testing.T) {
	raw := domain.RawAnalyzeResult{CategoryName: "充電器", Name: "Anker 充電器", Condition: "good", RestrictionCode: "none", RestrictionCertainty: "clear", MissingKeys: []string{"brand"}}
	h, token := photoRouter(&photoAI{raw: raw}, domain.ItemActive)
	rec := do(h, http.MethodPost, "/items/analyze", token, `{"image_ids":["31"],"description":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", rec.Code, rec.Body)
	}
	var got struct {
		Questions []struct {
			Key      string `json:"key"`
			Required bool   `json:"required"`
			Choices  []struct {
				Value     string `json:"value"`
				Condition string `json:"condition"`
			} `json:"choices"`
		} `json:"questions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	qs := got.Questions
	// 充電器なので、最後に PSE マーク（読み取りの側で足りない項目に足される）
	if len(qs) != 4 || qs[0].Key != "damage" || !qs[0].Required || qs[1].Key != "accessories" || qs[1].Required || qs[2].Key != "brand" || qs[3].Key != domain.PSEMarkKey {
		t.Fatalf("questions = %+v", qs)
	}
	if len(qs[0].Choices) != 3 || qs[0].Choices[0].Condition != "good" || qs[0].Choices[0].Value == "" || qs[2].Choices == nil || len(qs[2].Choices) != 0 {
		t.Errorf("choices = %+v", qs)
	}
}
