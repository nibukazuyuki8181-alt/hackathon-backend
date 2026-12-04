package usecase

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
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
	// MaxImagePixels は、読み込む写真の画素数（縦×横）の上限。
	// 小さなファイルでも、展開すると巨大になる画像（数万×数万 px）でメモリを使い切らないように、展開する前に確かめる。
	MaxImagePixels = 40_000_000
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

var errImageTooManyPixels = domain.NewError(domain.KindBadRequest, "image_too_many_pixels", "写真が大きすぎます（縦×横が4000万画素まで）。小さくしてから選んでください")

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
	if errors.Is(err, errTooManyPixels) {
		return UploadedImage{}, errImageTooManyPixels
	}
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

var errTooManyPixels = errors.New("too many pixels")

// checkPixels は、画像を展開する前に、ヘッダーだけ読んで縦横の大きさを確かめる。
func checkPixels(data []byte) error {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return fmt.Errorf("empty image")
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxImagePixels {
		return errTooManyPixels
	}
	return nil
}

// reencode は画像を読み込み、大きすぎれば縮小して JPEG に書き直す。画素数が上限を超える画像は、展開せずに断る。
func reencode(data []byte) ([]byte, error) {
	if err := checkPixels(data); err != nil {
		return nil, err
	}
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
	if errors.Is(err, errTooManyPixels) {
		return "", errImageTooManyPixels
	}
	if err != nil {
		return "", errBadImage
	}
	name := fmt.Sprintf("avatars/%d/%s.jpg", user.ID, randomHex(16))
	if err := u.storage.Put(ctx, name, clean, "image/jpeg"); err != nil {
		return "", err
	}
	return name, nil
}
