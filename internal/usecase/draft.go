package usecase

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// DraftUsecase は出品の下書きと、やることリスト。
type DraftUsecase struct {
	drafts domain.DraftRepository
	images domain.ItemImageRepository
	todos  domain.TodoRepository
}

// NewDraftUsecase を作る。
func NewDraftUsecase(drafts domain.DraftRepository, images domain.ItemImageRepository, todos domain.TodoRepository) *DraftUsecase {
	return &DraftUsecase{drafts: drafts, images: images, todos: todos}
}

var (
	errDraftNotFound = domain.NewError(domain.KindNotFound, "not_found", "下書きが見つかりません")
	errDraftData     = domain.NewError(domain.KindBadRequest, "invalid_draft", "下書きの内容を保存できませんでした")
	errDraftTooMany  = domain.NewError(domain.KindConflict, "too_many_drafts", "下書きは20件までです。使わない下書きを消してください")
)

// validDraft は、JSON のオブジェクトで、大きすぎないこと。
func validDraft(data []byte) bool {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || len(data) > domain.MaxDraftBytes || data[0] != '{' {
		return false
	}
	var obj map[string]json.RawMessage
	return json.Unmarshal(data, &obj) == nil
}

// Save は下書きを保存する。id が 0 なら新しく作る。
func (u *DraftUsecase) Save(ctx context.Context, user domain.User, id uint64, data []byte) (domain.Draft, error) {
	if !validDraft(data) {
		return domain.Draft{}, errDraftData
	}
	if id != 0 {
		d, err := u.drafts.Update(ctx, id, user.ID, data)
		if errors.Is(err, domain.ErrNotFound) {
			return d, errDraftNotFound
		}
		return d, err
	}
	list, err := u.drafts.ListByOwner(ctx, user.ID)
	if err != nil {
		return domain.Draft{}, err
	}
	if len(list) >= domain.MaxDrafts {
		return domain.Draft{}, errDraftTooMany
	}
	return u.drafts.Create(ctx, user.ID, data)
}

// DraftView は、下書きと、まだ出品に使われていない本人の写真。
type DraftView struct {
	Draft  domain.Draft
	Images []domain.ItemImage
}

// Get は本人の下書き。写真は、まだ出品に使われていない本人のものだけを返す。
func (u *DraftUsecase) Get(ctx context.Context, user domain.User, id uint64) (DraftView, error) {
	d, err := u.drafts.Find(ctx, id, user.ID)
	if errors.Is(err, domain.ErrNotFound) {
		return DraftView{}, errDraftNotFound
	}
	if err != nil {
		return DraftView{}, err
	}
	return DraftView{Draft: d, Images: u.usableImages(ctx, user, d.ImageIDs())}, nil
}

// usableImages は、ids のうち、本人がアップロードして出品にまだ使っていない写真。
func (u *DraftUsecase) usableImages(ctx context.Context, user domain.User, ids []uint64) []domain.ItemImage {
	var out []domain.ItemImage
	for _, id := range ids {
		imgs, err := u.images.FindOwned(ctx, user.ID, []uint64{id})
		if err == nil && len(imgs) == 1 && imgs[0].ItemID == nil {
			out = append(out, imgs[0])
		}
	}
	return out
}

// List は本人の下書き（新しい順）と、それぞれの先頭の写真。
func (u *DraftUsecase) List(ctx context.Context, user domain.User) ([]DraftView, error) {
	list, err := u.drafts.ListByOwner(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	out := make([]DraftView, 0, len(list))
	for _, d := range list {
		v := DraftView{Draft: d}
		if ids := d.ImageIDs(); len(ids) > 0 {
			v.Images = u.usableImages(ctx, user, ids[:1])
		}
		out = append(out, v)
	}
	return out, nil
}

// Delete は本人の下書きを消す。
func (u *DraftUsecase) Delete(ctx context.Context, user domain.User, id uint64) error {
	if err := u.drafts.Delete(ctx, id, user.ID); errors.Is(err, domain.ErrNotFound) {
		return errDraftNotFound
	} else if err != nil {
		return err
	}
	return nil
}

// Todos は、やることリスト。
func (u *DraftUsecase) Todos(ctx context.Context, user domain.User) ([]domain.Todo, error) {
	return u.todos.Todos(ctx, user.ID)
}
