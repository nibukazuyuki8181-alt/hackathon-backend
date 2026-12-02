package domain

import (
	"context"
	"time"
)

// ImageKind は写真の種類。
type ImageKind string

const (
	ImageMain      ImageKind = "main"      // 本体
	ImageLabel     ImageKind = "label"     // 型番ラベル
	ImageDamage    ImageKind = "damage"    // 傷や汚れ
	ImageAccessory ImageKind = "accessory" // 付属品
)

// Valid は、決まった値かどうか。
func (k ImageKind) Valid() bool {
	switch k {
	case ImageMain, ImageLabel, ImageDamage, ImageAccessory:
		return true
	}
	return false
}

// ItemImage は商品の写真。出品前は ItemID が nil。
type ItemImage struct {
	ID         uint64
	ItemID     *uint64
	OwnerID    uint64
	ObjectName string
	Kind       ImageKind
	SortOrder  uint8
	CreatedAt  time.Time
}

// ItemImageRepository は item_images の読み書き。
type ItemImageRepository interface {
	Create(ctx context.Context, img ItemImage) (ItemImage, error)
	// FindOwned は、ownerID の人がアップロードした写真だけを ids の順で返す。1つでも見つからなければ ErrNotFound。
	FindOwned(ctx context.Context, ownerID uint64, ids []uint64) ([]ItemImage, error)
}

// ImageStorage は写真の保存先（Cloud Storage）。写真は公開しない。
type ImageStorage interface {
	Put(ctx context.Context, name string, data []byte, contentType string) error
	Get(ctx context.Context, name string) ([]byte, error)
	// SignedURL は、期限付きで写真を見られるURLを作る。
	SignedURL(ctx context.Context, name string, ttl time.Duration) (string, error)
}
