package usecase

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/gif" // 読み込める形式を登録する
	"image/jpeg"
	_ "image/png"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

const (
	// MaxUploadBytes は、写真1枚の大きさの上限。
	MaxUploadBytes = 10 << 20
	// maxImageSide は、保存する写真の長い辺の上限（px）。読み取りと表示にはこれで足りる。
	maxImageSide = 1600
	// SignedURLTTL は、写真を見られるURLの有効期限。
	SignedURLTTL = time.Hour
)

// ImageUsecase は商品写真のアップロード。
type ImageUsecase struct {
	images  domain.ItemImageRepository
	storage domain.ImageStorage
}

// NewImageUsecase を作る。
func NewImageUsecase(images domain.ItemImageRepository, storage domain.ImageStorage) *ImageUsecase {
	return &ImageUsecase{images: images, storage: storage}
}

// UploadedImage はアップロードした写真。
type UploadedImage struct {
	ID  uint64
	URL string
}

var errBadImage = domain.NewError(domain.KindBadRequest, "invalid_image", "写真を読み込めませんでした。JPEG・PNG・WebP の写真を選んでください")

// Upload は写真を保存する。いったん画像として読み込み、JPEG に書き直すので、
// 位置情報などのメタデータ（EXIF）は残らない。向きはフロントエンドで直してから送る。
func (u *ImageUsecase) Upload(ctx context.Context, user domain.User, kind domain.ImageKind, data []byte) (UploadedImage, error) {
	if !kind.Valid() {
		return UploadedImage{}, domain.NewError(domain.KindBadRequest, "invalid_kind", "写真の種類が正しくありません")
	}
	if len(data) == 0 || len(data) > MaxUploadBytes {
		return UploadedImage{}, domain.NewError(domain.KindBadRequest, "image_too_large", "写真は10MBまでです")
	}
	clean, err := reencode(data)
	if err != nil {
		return UploadedImage{}, errBadImage
	}

	name := fmt.Sprintf("items/%d/%s.jpg", user.ID, randomHex(16))
	if err := u.storage.Put(ctx, name, clean, "image/jpeg"); err != nil {
		return UploadedImage{}, err
	}
	img, err := u.images.Create(ctx, domain.ItemImage{OwnerID: user.ID, ObjectName: name, Kind: kind})
	if err != nil {
		return UploadedImage{}, err
	}
	url, err := u.storage.SignedURL(ctx, name, SignedURLTTL)
	if err != nil {
		return UploadedImage{}, err
	}
	return UploadedImage{ID: img.ID, URL: url}, nil
}

// reencode は画像を読み込み、大きすぎれば縮小して JPEG に書き直す。
func reencode(data []byte) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return nil, fmt.Errorf("empty image")
	}
	if long := max(w, h); long > maxImageSide {
		w, h = w*maxImageSide/long, h*maxImageSide/long
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src) // 透明な部分は白にする
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// UploadAvatar はアイコン写真を保存する（メタデータは残さない）。保存先の名前を返す。
func (u *ImageUsecase) UploadAvatar(ctx context.Context, user domain.User, data []byte) (string, error) {
	if len(data) == 0 || len(data) > MaxUploadBytes {
		return "", domain.NewError(domain.KindBadRequest, "image_too_large", "写真は10MBまでです")
	}
	clean, err := reencode(data)
	if err != nil {
		return "", errBadImage
	}
	name := fmt.Sprintf("avatars/%d/%s.jpg", user.ID, randomHex(16))
	if err := u.storage.Put(ctx, name, clean, "image/jpeg"); err != nil {
		return "", err
	}
	return name, nil
}
