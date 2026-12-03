package domain

import (
	"context"
	"encoding/json"
	"strconv"
	"time"
)

const (
	// MaxDraftBytes は、下書き1件の大きさの上限。
	MaxDraftBytes = 32 << 10
	// MaxDrafts は、1人が持てる下書きの数。
	MaxDrafts = 20
)

// Draft は出品の下書き。Data は出品フォームの内容（フロントエンドが決める形の JSON オブジェクト）。
// サーバーが読むのは、一覧に出す商品名と、写真の ID だけ。
type Draft struct {
	ID        uint64
	OwnerID   uint64
	Data      json.RawMessage
	UpdatedAt time.Time
}

// DraftFields は、Data のうちサーバーが読む部分。
type DraftFields struct {
	Name   string `json:"name"`
	Photos []struct {
		ImageID string `json:"image_id"` // API の写真の ID は文字列（POST /items/images の image_id）
	} `json:"photos"`
}

// Fields は Data から商品名と写真の ID を取り出す（読めなければ空）。
func (d Draft) Fields() DraftFields {
	var f DraftFields
	_ = json.Unmarshal(d.Data, &f)
	return f
}

// ImageIDs は、下書きの写真の ID（並び順のまま）。
func (d Draft) ImageIDs() []uint64 {
	var ids []uint64
	for _, p := range d.Fields().Photos {
		if id, err := strconv.ParseUint(p.ImageID, 10, 64); err == nil && id != 0 {
			ids = append(ids, id)
		}
	}
	return ids
}

// DraftRepository は下書きの読み書き。本人のものでなければ ErrNotFound。
type DraftRepository interface {
	Create(ctx context.Context, ownerID uint64, data []byte) (Draft, error)
	Update(ctx context.Context, id, ownerID uint64, data []byte) (Draft, error)
	Find(ctx context.Context, id, ownerID uint64) (Draft, error)
	ListByOwner(ctx context.Context, ownerID uint64) ([]Draft, error)
	Delete(ctx context.Context, id, ownerID uint64) error
}

// TodoKind は、やることの種類。
type TodoKind string

const (
	TodoApprove TodoKind = "approve" // 取引内容の確認（自分の承認待ち）
	TodoShip    TodoKind = "ship"    // 発送（自分が売り手で、発送待ち）
	TodoDraft   TodoKind = "draft"   // 出品の下書きを仕上げる
	TodoRate    TodoKind = "rate"    // 取引の相手を評価する（受け取りのあと）
	TodoCancel  TodoKind = "cancel"  // 相手からのキャンセルの申請に答える
)

// Todo は、やることリストの1行。RefID は種類ごとに、交渉・取引・下書きの ID。
type Todo struct {
	Kind     TodoKind
	RefID    uint64
	Title    string
	Deadline *time.Time
	At       time.Time
}

// TodoRepository は、やることリストを状態から作る（専用のテーブルは持たない）。
type TodoRepository interface {
	Todos(ctx context.Context, userID uint64) ([]Todo, error)
}
