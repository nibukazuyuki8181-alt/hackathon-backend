package domain

// VerificationStatus は、項目の値がどれくらい確かか（要件一覧 5章）。
// マッチングで「一致」とみなすのは observed と user_confirmed だけ。
type VerificationStatus string

const (
	StatusUnknown       VerificationStatus = "unknown"        // 分からない
	StatusInferred      VerificationStatus = "inferred"       // 外観からの推測・計算
	StatusObserved      VerificationStatus = "observed"       // 写真の文字やラベルから読み取った
	StatusUserConfirmed VerificationStatus = "user_confirmed" // 出品者が書いた・入力した
)

// AttributeSource は、値の出どころ。
type AttributeSource string

const (
	SourcePhoto       AttributeSource = "photo"
	SourceDescription AttributeSource = "description"
	SourceUser        AttributeSource = "user"
)

// Attribute は商品の項目1つ。値が分からないときは Value が nil。
type Attribute struct {
	Key    string
	Value  *string
	Status VerificationStatus
	Source *AttributeSource
}

// NormalizeAttributes は、出品者が送ってきた項目を検証して、そのカテゴリの項目だけにそろえる。
// 足りない項目は unknown で埋める。出どころが user の値（出品者が直した値）は user_confirmed にする。
func NormalizeAttributes(cat Category, in []Attribute) []Attribute {
	byKey := map[string]Attribute{}
	for _, a := range in {
		if _, dup := byKey[a.Key]; !dup {
			byKey[a.Key] = a
		}
	}
	keys := cat.KeysOf()
	out := make([]Attribute, 0, len(keys))
	for _, k := range keys {
		a, ok := byKey[k]
		if !ok || a.Value == nil {
			out = append(out, Attribute{Key: k, Status: StatusUnknown})
			continue
		}
		v := truncate(trimSpace(*a.Value), maxAttrValueLength)
		if v == "" || a.Source == nil {
			out = append(out, Attribute{Key: k, Status: StatusUnknown})
			continue
		}
		src, status := *a.Source, a.Status
		switch src {
		case SourceUser, SourceDescription:
			status = StatusUserConfirmed
		case SourcePhoto:
			if status != StatusObserved && status != StatusInferred {
				status = StatusInferred
			}
		default:
			out = append(out, Attribute{Key: k, Status: StatusUnknown})
			continue
		}
		out = append(out, Attribute{Key: k, Value: &v, Status: status, Source: &src})
	}
	return out
}
