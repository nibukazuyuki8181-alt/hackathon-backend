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
	// 写真の読み取りのときの AI の判定（出品禁止物のルール）。読み取っていなければ空
	RestrictionCode      string
	RestrictionCertainty string
}

// ItemImageRepository は item_images の読み書き。
type ItemImageRepository interface {
	Create(ctx context.Context, img ItemImage) (ItemImage, error)
	// FindOwned は、ownerID の人がアップロードした写真だけを ids の順で返す。1つでも見つからなければ ErrNotFound。
	FindOwned(ctx context.Context, ownerID uint64, ids []uint64) ([]ItemImage, error)
	// SetRestriction は、写真の読み取りのときの AI の判定を、読み取った写真（本人のもの）に残す。
	SetRestriction(ctx context.Context, ownerID uint64, ids []uint64, code, certainty string) error
}

// ImageRestriction は、写真に残っている AI の判定のうち、いちばんきびしいもの（分類と確かさ）。
// 出品のとき、サーバー側でもう一度判定するのに使う。読み取りを通していなければ、どちらも空。
func ImageRestriction(imgs []ItemImage) (code, certainty string) {
	best := NoRestriction
	for _, img := range imgs {
		if r := Decide(img.RestrictionCode, img.RestrictionCertainty, nil); r.severity() > best.severity() {
			best, code, certainty = r, img.RestrictionCode, img.RestrictionCertainty
		}
	}
	return code, certainty
}

// ImageStorage は写真の保存先（Cloud Storage）。写真は公開しない。
type ImageStorage interface {
	Put(ctx context.Context, name string, data []byte, contentType string) error
	Get(ctx context.Context, name string) ([]byte, error)
	// SignedURL は、期限付きで写真を見られるURLを作る。
	SignedURL(ctx context.Context, name string, ttl time.Duration) (string, error)
}
