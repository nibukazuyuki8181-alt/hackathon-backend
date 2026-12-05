package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// seedPartners は、相手役のアカウントだけを持つ（SeedUsers）。
type seedPartners struct{ byEmail map[string]domain.User }

func (s *seedPartners) FindByEmail(_ context.Context, email string) (domain.User, error) {
	u, ok := s.byEmail[email]
	if !ok {
		return u, domain.ErrNotFound
	}
	return u, nil
}
func (s *seedPartners) Create(_ context.Context, u domain.User) (domain.User, error) {
	u.ID = uint64(len(s.byEmail) + 1)
	s.byEmail[u.Email] = u
	return u, nil
}
func (*seedPartners) SetDemo(context.Context, uint64, bool) error { return nil }
func (*seedPartners) UpdateProfile(context.Context, uint64, *string, *string, *string) error {
	return nil
}
func (*seedPartners) SetAddress(context.Context, uint64, domain.Address) error { return nil }

// seedItems は、作った出品と、結び付けた写真を覚える。
type seedItems struct {
	domain.ItemRepository
	created  []domain.Item
	imageIDs [][]uint64 // created と同じ並びの、結び付けた写真
	deleted  int
}

func (s *seedItems) Create(_ context.Context, it domain.Item, _ []domain.Attribute, imageIDs []uint64) (domain.Item, error) {
	it.ID = uint64(len(s.created) + 1)
	s.created = append(s.created, it)
	s.imageIDs = append(s.imageIDs, imageIDs)
	return it, nil
}
func (s *seedItems) ListByOwner(_ context.Context, owner uint64) ([]domain.ItemSummary, error) {
	var out []domain.ItemSummary
	for _, it := range s.created {
		if it.OwnerID == owner {
			out = append(out, domain.ItemSummary{Item: it})
		}
	}
	return out, nil
}
func (s *seedItems) Delete(context.Context, uint64) error {
	s.deleted++
	return nil
}

// seedCategories は、用意したデータに出てくる分類を、すべて末端の分類として返す。
type seedCategories struct{ names []string }

func (s seedCategories) List(context.Context) ([]domain.Category, error) {
	out := make([]domain.Category, 0, len(s.names))
	for i, n := range s.names {
		out = append(out, domain.Category{ID: uint32(i + 1), Name: n, Leaf: true})
	}
	return out, nil
}

// seedStorage は、置いてある写真の名前。err があれば、確かめられない。
type seedStorage struct {
	have map[string]bool
	err  error
}

func (s seedStorage) Exists(_ context.Context, name string) (bool, error) {
	return s.have[name], s.err
}

func newSeedForTest(t *testing.T, storage SeedImages) (*SeedUsecase, *seedItems, *memImages, seedData) {
	t.Helper()
	var d seedData
	if err := json.Unmarshal(demoSeedJSON, &d); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	var names []string
	for _, it := range d.Items {
		if !seen[it.Category] {
			seen[it.Category] = true
			names = append(names, it.Category)
		}
	}
	for _, in := range d.Intents {
		if !seen[in.Category] {
			seen[in.Category] = true
			names = append(names, in.Category)
		}
	}
	items := &seedItems{}
	images := &memImages{}
	u, err := NewSeedUsecase(&seedPartners{byEmail: map[string]domain.User{}}, items, images, storage,
		&memIntents{rows: map[uint64]domain.Intent{}}, seedCategories{names})
	if err != nil {
		t.Fatal(err)
	}
	return u, items, images, d
}

// 用意したデータの写真は、決まった場所（seed/items/）の JPEG で、同じ写真を2つの出品に使わない。
func TestSeedDataImages(t *testing.T) {
	var d seedData
	if err := json.Unmarshal(demoSeedJSON, &d); err != nil {
		t.Fatal(err)
	}
	used := map[string]string{}
	for _, it := range d.Items {
		if it.Image == "" {
			continue
		}
		if !strings.HasPrefix(it.Image, SeedImagePrefix) || !strings.HasSuffix(it.Image, ".jpg") || strings.Contains(it.Image, "..") {
			t.Errorf("%q: bad image name %q", it.Name, it.Image)
		}
		if other, ok := used[it.Image]; ok {
			t.Errorf("%q and %q share the image %q", other, it.Name, it.Image)
		}
		used[it.Image] = it.Name
	}
	if len(used) == 0 {
		t.Error("no seed item has an image")
	}
}

// 写真が置いてある出品には main の写真を1枚付け、置いていない出品・写真のない出品は写真なしで作る。
// 入れ直しても、写真は作らず・消さず、同じ写真を指す行を足すだけ。
func TestSeedAttachesPreparedImages(t *testing.T) {
	var d seedData
	if err := json.Unmarshal(demoSeedJSON, &d); err != nil {
		t.Fatal(err)
	}
	// 写真のある出品のうち、最初の1つだけは保存先にないことにする
	have := map[string]bool{}
	missing := ""
	for _, it := range d.Items {
		if it.Image == "" {
			continue
		}
		if missing == "" {
			missing = it.Image
			continue
		}
		have[it.Image] = true
	}
	u, items, images, _ := newSeedForTest(t, seedStorage{have: have})

	res, err := u.Reset(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Items != len(d.Items) || res.Images != len(have) || res.MissingImages != 1 {
		t.Fatalf("result = %+v, want %d items, %d images, 1 missing", res, len(d.Items), len(have))
	}
	if len(images.rows) != len(have) {
		t.Fatalf("image rows = %d, want %d", len(images.rows), len(have))
	}
	sellerID := items.created[0].OwnerID
	for _, img := range images.rows {
		if img.Kind != domain.ImageMain || img.OwnerID != sellerID || img.ItemID != nil || !have[img.ObjectName] {
			t.Errorf("bad image row %+v", img)
		}
	}
	for i, it := range d.Items {
		ids := items.imageIDs[i]
		if want := have[it.Image]; (len(ids) == 1) != want {
			t.Errorf("%q (image %q): attached %v, want attached=%v", it.Name, it.Image, ids, want)
		} else if want && images.rows[ids[0]-1].ObjectName != it.Image {
			t.Errorf("%q: attached %q, want %q", it.Name, images.rows[ids[0]-1].ObjectName, it.Image)
		}
	}

	// もう一度入れ直す: 前の出品を取り下げ、同じ写真を指す行を足す
	res, err = u.Reset(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.RemovedItems != len(d.Items) || res.Images != len(have) || len(images.rows) != 2*len(have) {
		t.Errorf("second reset = %+v, image rows = %d", res, len(images.rows))
	}
}

// 写真があるかを確かめられないときは、何も取り下げず・作らずにやめる。
func TestSeedStopsBeforeChangingWhenStorageFails(t *testing.T) {
	u, items, images, _ := newSeedForTest(t, seedStorage{})
	if _, err := u.Reset(context.Background()); err != nil {
		t.Fatal(err)
	}
	created, rows := len(items.created), len(images.rows)

	u.storage = seedStorage{err: errors.New("storage down")}
	if _, err := u.Reset(context.Background()); err == nil {
		t.Fatal("want error")
	}
	if items.deleted != 0 || len(items.created) != created || len(images.rows) != rows {
		t.Errorf("changed after a storage error: deleted=%d created=%d rows=%d", items.deleted, len(items.created), len(images.rows))
	}
}
