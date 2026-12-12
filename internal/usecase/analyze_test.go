package usecase

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

type memImages struct{ rows []domain.ItemImage }

func (m *memImages) Create(_ context.Context, img domain.ItemImage) (domain.ItemImage, error) {
	img.ID = uint64(len(m.rows) + 1)
	m.rows = append(m.rows, img)
	return img, nil
}

func (m *memImages) FindOwned(_ context.Context, owner uint64, ids []uint64) ([]domain.ItemImage, error) {
	var out []domain.ItemImage
	for _, id := range ids {
		if id == 0 || int(id) > len(m.rows) || m.rows[id-1].OwnerID != owner {
			return nil, domain.ErrNotFound
		}
		out = append(out, m.rows[id-1])
	}
	return out, nil
}

func (m *memImages) SetRestriction(_ context.Context, owner uint64, ids []uint64, code, certainty string) error {
	for _, id := range ids {
		if int(id) <= len(m.rows) && m.rows[id-1].OwnerID == owner {
			m.rows[id-1].RestrictionCode, m.rows[id-1].RestrictionCertainty = code, certainty
		}
	}
	return nil
}

type memStorage struct{ files map[string][]byte }

func (m *memStorage) Put(_ context.Context, name string, data []byte, _ string) error {
	m.files[name] = data
	return nil
}
func (m *memStorage) Get(_ context.Context, name string) ([]byte, error) { return m.files[name], nil }
func (m *memStorage) SignedURL(_ context.Context, name string, _ time.Duration) (string, error) {
	return "https://signed/" + name, nil
}

type memCategories struct{}

func (memCategories) List(context.Context) ([]domain.Category, error) {
	return []domain.Category{{ID: 1, Name: "充電器・モバイルバッテリー", AttributeKeys: []string{"brand"}, Leaf: true}, {ID: 7, Name: "その他", Leaf: true}}, nil
}

type fakeAI struct {
	got   domain.AnalyzeInput
	err   error
	judge func(domain.JudgeMatchInput) domain.MatchJudgement
	// 出品禁止物のルールの、AI の判定（分類と確かさ）
	restriction, certainty string
	pse                    bool   // 写真に PSE マークが写っている
	calls                  int    // 写真の読み取りを呼んだ回数
	description            string // AI が作った説明文の下書き
	issue                  string // 探しものとして受け付けない理由の、AI の判定
}

func (f *fakeAI) AnalyzeItem(_ context.Context, in domain.AnalyzeInput) (domain.RawAnalyzeResult, error) {
	f.got = in
	f.calls++
	return domain.RawAnalyzeResult{PSEMarkVisible: f.pse, CategoryName: "充電器・モバイルバッテリー", Name: "Anker", Condition: "good",
		Attributes:      []domain.RawAttribute{{Key: "brand", Value: "Anker", Status: "observed", Source: "photo"}},
		RestrictionCode: f.restriction, RestrictionCertainty: f.certainty, Description: f.description}, f.err
}

func (f *fakeAI) ParseIntent(_ context.Context, in domain.ParseIntentInput) (domain.RawIntentConditions, error) {
	return domain.RawIntentConditions{CategoryName: "充電器・モバイルバッテリー", Required: []domain.Criterion{{Key: "brand", Op: domain.OpEq, Value: "Anker"}},
		DesiredCondition: "good", Summary: in.Text, BudgetYen: 7000, RestrictionCode: f.restriction, RestrictionCertainty: f.certainty, Issue: f.issue}, f.err
}

func (f *fakeAI) JudgeMatch(_ context.Context, in domain.JudgeMatchInput) (domain.MatchJudgement, error) {
	if f.judge != nil {
		return f.judge(in), f.err
	}
	return domain.MatchJudgement{Score: 90, Scored: true}, f.err
}

func pngBytes(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func TestUploadAndAnalyze(t *testing.T) {
	imgs, st, ai := &memImages{}, &memStorage{files: map[string][]byte{}}, &fakeAI{}
	up := NewImageUsecase(imgs, st)
	an := NewAnalyzeUsecase(imgs, st, memCategories{}, ai)
	owner := domain.User{ID: 10}
	ctx := context.Background()

	res, err := up.Upload(ctx, owner, domain.ImageMain, pngBytes(3200, 1600))
	if err != nil {
		t.Fatal(err)
	}
	saved := st.files[imgs.rows[0].ObjectName]
	cfg, format, err := image.DecodeConfig(bytes.NewReader(saved))
	if err != nil || format != "jpeg" || cfg.Width != 1600 || cfg.Height != 800 {
		t.Errorf("saved image = %s %dx%d %v", format, cfg.Width, cfg.Height, err)
	}
	if res.URL == "" {
		t.Error("no url")
	}

	r, err := an.Analyze(ctx, owner, []uint64{res.ID}, "ケーブルなし")
	if err != nil || r.CategoryID != 1 || r.Name != "Anker" {
		t.Fatalf("analyze = %+v, %v", r, err)
	}
	if len(ai.got.Images) != 1 || ai.got.Description != "ケーブルなし" || ai.got.Images[0].ContentType != "image/jpeg" {
		t.Errorf("ai input = %+v", ai.got)
	}

	// 他人の写真は使えない
	if _, err := an.Analyze(ctx, domain.User{ID: 99}, []uint64{res.ID}, ""); kindOf(err) != domain.KindBadRequest {
		t.Errorf("other user: err = %v", err)
	}
	// AI が失敗したら、手で入力できる旨のエラー
	ai.err = errors.New("boom")
	if _, err := an.Analyze(ctx, owner, []uint64{res.ID}, ""); kindOf(err) != domain.KindUnavailable {
		t.Errorf("ai failure: err = %v", err)
	}
}

func TestUpload_Rejects(t *testing.T) {
	up := NewImageUsecase(&memImages{}, &memStorage{files: map[string][]byte{}})
	ctx := context.Background()
	if _, err := up.Upload(ctx, domain.User{ID: 1}, "selfie", pngBytes(10, 10)); kindOf(err) != domain.KindBadRequest {
		t.Errorf("bad kind: %v", err)
	}
	if _, err := up.Upload(ctx, domain.User{ID: 1}, domain.ImageMain, []byte("not an image")); kindOf(err) != domain.KindBadRequest {
		t.Errorf("bad data: %v", err)
	}
}

func TestAnalyze_Limits(t *testing.T) {
	an := NewAnalyzeUsecase(&memImages{}, &memStorage{}, memCategories{}, &fakeAI{})
	ids := make([]uint64, MaxItemImages+1)
	if _, err := an.Analyze(context.Background(), domain.User{ID: 1}, ids, ""); kindOf(err) != domain.KindBadRequest {
		t.Errorf("21 images: %v", err)
	}
}

func TestPickForAnalyze_BalancesKinds(t *testing.T) {
	var imgs []domain.ItemImage
	add := func(kind domain.ImageKind, n int) {
		for i := 0; i < n; i++ {
			imgs = append(imgs, domain.ItemImage{ID: uint64(len(imgs) + 1), Kind: kind})
		}
	}
	add(domain.ImageMain, 6)
	add(domain.ImageLabel, 2)
	add(domain.ImageDamage, 5)
	add(domain.ImageAccessory, 1)
	got := pickForAnalyze(imgs, 8)
	count := map[domain.ImageKind]int{}
	for _, g := range got {
		count[g.Kind]++
	}
	if len(got) != 8 || count[domain.ImageMain] != 3 || count[domain.ImageLabel] != 2 || count[domain.ImageDamage] != 2 || count[domain.ImageAccessory] != 1 {
		t.Errorf("picked %v", count)
	}
	if got[0].Kind != domain.ImageMain || got[1].Kind != domain.ImageLabel {
		t.Errorf("order = %v, %v", got[0].Kind, got[1].Kind)
	}
}

// pngHeader は、縦横の大きさだけが書かれた PNG の先頭（中身はない）。大きさの確かめは、ここまでしか読まない。
func pngHeader(w, h uint32) []byte {
	ihdr := make([]byte, 0, 17)
	ihdr = append(ihdr, "IHDR"...)
	ihdr = binary.BigEndian.AppendUint32(ihdr, w)
	ihdr = binary.BigEndian.AppendUint32(ihdr, h)
	ihdr = append(ihdr, 8, 6, 0, 0, 0) // 8bit RGBA
	out := []byte("\x89PNG\r\n\x1a\n")
	out = binary.BigEndian.AppendUint32(out, 13)
	out = append(out, ihdr...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(ihdr))
}

// 小さなファイルでも、展開すると巨大になる画像は、展開する前に断る（メモリを使い切らないように）。
func TestUpload_RejectsHugeDimensions(t *testing.T) {
	st := &memStorage{files: map[string][]byte{}}
	up := NewImageUsecase(&memImages{}, st)
	ctx := context.Background()
	huge := pngHeader(50000, 50000) // 25億画素。ファイルは数十バイト
	if _, err := up.Upload(ctx, domain.User{ID: 1}, domain.ImageMain, huge); codeOf(err) != "image_too_many_pixels" {
		t.Errorf("huge item photo: %v", err)
	}
	if _, err := up.UploadAvatar(ctx, domain.User{ID: 1}, huge); codeOf(err) != "image_too_many_pixels" {
		t.Errorf("huge avatar: %v", err)
	}
	if len(st.files) != 0 {
		t.Error("nothing should be stored")
	}
	// 上限ちょうどは大きさの確かめを通り、1画素でも超えると断る
	if err := checkPixels(pngHeader(8000, 5000)); err != nil {
		t.Errorf("40M pixels should pass the size check: %v", err)
	}
	if err := checkPixels(pngHeader(8000, 5001)); !errors.Is(err, errTooManyPixels) {
		t.Errorf("over the limit: %v", err)
	}
	// ふつうの写真はそのまま通る
	if _, err := up.Upload(ctx, domain.User{ID: 1}, domain.ImageMain, pngBytes(3200, 1600)); err != nil {
		t.Errorf("normal photo: %v", err)
	}
}

// 説明文の下書き: 出してよい文だけを返す。出品できないもの・読み取りの失敗では出さない。
func TestAnalyze_GeneratedDescription(t *testing.T) {
	draft := "Anker のモバイルバッテリーです。色は黒で、写真では目立つ傷は見当たりません。ケーブルは付きません。"
	cases := []struct {
		name        string
		description string // AI が返した下書き
		userText    string
		restriction string
		certainty   string
		want        string
	}{
		{"そのまま返す", "  " + draft + "\n", "ケーブルなし", "none", "clear", draft},
		{"返品に応じない記載があれば空", draft + "返品不可です。", "", "none", "clear", ""},
		{"連絡先があれば空", draft + "LINE の ID を教えてください。", "", "none", "clear", ""},
		{"金額があれば空", draft + "3000円でどうでしょう。", "", "none", "clear", ""},
		{"出品できないもの（AI の判定）には出さない", draft, "", "tobacco", "clear", ""},
		{"出品できないもの（言葉の照合）には出さない", draft, "ノークレームでお願いします", "none", "clear", ""},
		{"確かめてから出品するものには出す", draft, "", "brand", "clear", draft},
		{"AI が空を返したら空", "", "", "none", "clear", ""},
	}
	for _, c := range cases {
		imgs, st := &memImages{}, &memStorage{files: map[string][]byte{}}
		ai := &fakeAI{description: c.description, restriction: c.restriction, certainty: c.certainty}
		up := NewImageUsecase(imgs, st)
		an := NewAnalyzeUsecase(imgs, st, memCategories{}, ai)
		owner := domain.User{ID: 10}
		img, err := up.Upload(context.Background(), owner, domain.ImageMain, pngBytes(40, 40))
		if err != nil {
			t.Fatal(err)
		}
		res, err := an.Analyze(context.Background(), owner, []uint64{img.ID}, c.userText)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if res.GeneratedDescription != c.want {
			t.Errorf("%s: description = %q, want %q (restriction %+v)", c.name, res.GeneratedDescription, c.want, res.Restriction)
		}
		if ai.calls != 1 {
			t.Errorf("%s: gemini was called %d times, want 1", c.name, ai.calls)
		}
	}
}
