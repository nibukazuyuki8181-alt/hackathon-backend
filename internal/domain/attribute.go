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
