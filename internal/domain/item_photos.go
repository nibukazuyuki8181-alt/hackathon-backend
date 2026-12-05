package domain

import "strings"

// 出品した商品に、あとから写真を足す（「商品からのお願い」に、写真で答える）。
// 足した写真だけを読み取り、いまの項目に混ぜる。決めつけないための決まり:
//   - 埋めるのは、いま未確認（unknown）か推定（inferred）の項目だけ。写真からはっきり読めた値（observed）で埋める
//   - 出品者が確かめた値（user_confirmed）と、すでに写真から読めている値（observed）は書き換えない
//   - 値が食い違ったときは書き換えず、食い違いとして返す（どちらが正しいかは出品者が決める）
//   - 商品名・カテゴリ・商品の状態・金額は変えない（この関数は項目しか扱わない）

const (
	// MaxAddImages は、1回に足せる写真の枚数（読み取りに送る枚数の上限と同じ）。
	MaxAddImages = 8
	// MaxItemImageCount は、1つの商品に付けられる写真の枚数の上限。
	MaxItemImageCount = 20
	// PSEMarkPresent は、PSE マークが確かめられたときに項目に入れる値。
	PSEMarkPresent = "あり"
)

// AttributeConflict は、すでにある値と、足した写真から読めた値の食い違い。
type AttributeConflict struct {
	Key     string
	Current string // いまの値
	Photo   string // 写真から読めた値
}

// sameValue は、表記のゆれ（全角・半角、大文字・小文字、カタカナ・ひらがな、空白）を除いて同じ値か。
func sameValue(a, b string) bool {
	return foldText(a) == foldText(b)
}

// MergePhotoAttributes は、足した写真から読み取った項目（read）を、いまの項目（current）に混ぜる。
// pseVisible は、写真に PSE マークがはっきり写っていたか（項目に pse_mark があって未確認なら、確認済みにする）。
// merged はいまの項目と同じ並び。filled は今回確認済みになった項目のキー、conflicts は食い違い。
// 出品にない項目（カテゴリの項目でないもの）は足さない。
func MergePhotoAttributes(current, read []Attribute, pseVisible bool) (merged []Attribute, filled []string, conflicts []AttributeConflict) {
	seen := map[string]Attribute{}
	for _, a := range read {
		// 写真からはっきり読めた値だけを使う（推定・説明文からの値・空の値は使わない）
		if a.Status != StatusObserved || a.Value == nil || strings.TrimSpace(*a.Value) == "" {
			continue
		}
		if _, dup := seen[a.Key]; !dup {
			seen[a.Key] = a
		}
	}
	if pseVisible {
		v, src := PSEMarkPresent, SourcePhoto
		seen[PSEMarkKey] = Attribute{Key: PSEMarkKey, Value: &v, Status: StatusObserved, Source: &src}
	}
	merged = make([]Attribute, 0, len(current))
	filled, conflicts = []string{}, []AttributeConflict{}
	for _, cur := range current {
		photo, ok := seen[cur.Key]
		if !ok {
			merged = append(merged, cur)
			continue
		}
		value := truncate(strings.TrimSpace(*photo.Value), maxAttrValueLength)
		switch {
		case cur.Status == StatusUnknown || cur.Status == StatusInferred || cur.Value == nil:
			src := SourcePhoto
			merged = append(merged, Attribute{Key: cur.Key, Value: &value, Status: StatusObserved, Source: &src})
			filled = append(filled, cur.Key)
		case !sameValue(*cur.Value, value):
			merged = append(merged, cur)
			conflicts = append(conflicts, AttributeConflict{Key: cur.Key, Current: *cur.Value, Photo: value})
		default:
			merged = append(merged, cur)
		}
	}
	return merged, filled, conflicts
}

// 写真を足せないときの理由（repository が返す）。
var (
	ErrItemNegotiating = errorString("item is negotiating") // 金額がまとまって、購入者の手続きを待っている
	ErrTooManyImages   = errorString("too many images")     // 合計が上限を超える
)

// RemoveConfirmed は、一致の判定で「確かめられなかった項目」として残してある名前（unconfirmed）から、
// 確認済みになった項目（confirmed は項目のキー）を外す。名前は、項目のキー（model）か表示名（型番）で書かれている。
// 自由項目（購入者が付けた名前）は、どの項目に当たるか分からないので残す。
func RemoveConfirmed(unconfirmed, confirmed []string) []string {
	done := map[string]bool{}
	for _, k := range confirmed {
		done[foldText(k)] = true
		if label := AttributeLabels[k]; label != "" {
			done[foldText(label)] = true
		}
	}
	out := []string{}
	for _, name := range unconfirmed {
		if !done[foldText(name)] {
			out = append(out, name)
		}
	}
	return out
}

// CanAddPhotos は、出品に写真を足せるか。募集中か、金額を相談中（交渉が running）なら足せる。
// まとまって購入者を待っている（agreed）出品は ErrItemNegotiating、売れた・削除した出品は ErrItemUnavailable。
func CanAddPhotos(status ItemStatus, negotiation NegotiationStatus) error {
	switch {
	case status == ItemActive:
		return nil
	case status == ItemNegotiating && negotiation == NegRunning:
		return nil
	case status == ItemNegotiating:
		return ErrItemNegotiating
	}
	return ErrItemUnavailable
}
