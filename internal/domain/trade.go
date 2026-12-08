package domain

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Address は発送先の住所（1人1件）。購入が確定したときに取引へ写し取り、出品者に発送先として見せる。
type Address struct {
	RecipientName string `json:"recipient_name"`
	PostalCode    string `json:"postal_code"`
	Prefecture    string `json:"prefecture"`
	City          string `json:"city"`
	Street        string `json:"street"`
	Building      string `json:"building"`
	Phone         string `json:"phone"`
}

var (
	postalRe = regexp.MustCompile(`^\d{3}-?\d{4}$`)
	phoneRe  = regexp.MustCompile(`^0\d{1,4}-?\d{1,4}-?\d{3,4}$`)
)

// Prefectures は都道府県の一覧。
var Prefectures = []string{"北海道", "青森県", "岩手県", "宮城県", "秋田県", "山形県", "福島県", "茨城県", "栃木県", "群馬県", "埼玉県", "千葉県", "東京都", "神奈川県",
	"新潟県", "富山県", "石川県", "福井県", "山梨県", "長野県", "岐阜県", "静岡県", "愛知県", "三重県", "滋賀県", "京都府", "大阪府", "兵庫県", "奈良県", "和歌山県",
	"鳥取県", "島根県", "岡山県", "広島県", "山口県", "徳島県", "香川県", "愛媛県", "高知県", "福岡県", "佐賀県", "長崎県", "熊本県", "大分県", "宮崎県", "鹿児島県", "沖縄県"}

// NormalizeAddress は住所を確かめて整える（郵便番号は 123-4567 の形にする）。
func NormalizeAddress(a Address) (Address, error) {
	tr := func(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "　", " ")) }
	a = Address{RecipientName: tr(a.RecipientName), PostalCode: tr(a.PostalCode), Prefecture: tr(a.Prefecture), City: tr(a.City),
		Street: tr(a.Street), Building: tr(a.Building), Phone: strings.ReplaceAll(tr(a.Phone), "ー", "-")}
	if a.RecipientName == "" || utf8.RuneCountInString(a.RecipientName) > 60 {
		return Address{}, PersonalError{"recipient_name", "お届け先の氏名を入力してください"}
	}
	if !postalRe.MatchString(a.PostalCode) {
		return Address{}, PersonalError{"postal_code", "郵便番号は 123-4567 の形で入力してください"}
	}
	if !strings.Contains(a.PostalCode, "-") {
		a.PostalCode = a.PostalCode[:3] + "-" + a.PostalCode[3:]
	}
	known := false
	for _, p := range Prefectures {
		known = known || p == a.Prefecture
	}
	if !known {
		return Address{}, PersonalError{"prefecture", "都道府県を選んでください"}
	}
	if a.City == "" || utf8.RuneCountInString(a.City) > 60 {
		return Address{}, PersonalError{"city", "市区町村を入力してください"}
	}
	if a.Street == "" || utf8.RuneCountInString(a.Street) > 100 {
		return Address{}, PersonalError{"street", "番地を入力してください"}
	}
	if utf8.RuneCountInString(a.Building) > 100 {
		return Address{}, PersonalError{"building", "建物名は100文字以内で入力してください"}
	}
	if !phoneRe.MatchString(a.Phone) {
		return Address{}, PersonalError{"phone", "電話番号を確かめてください（例: 090-1234-5678）"}
	}
	return a, nil
}

// DemoAddress は、相手役（デモ用）の買い手の送り先。実在しない見本の住所で、発送の画面に出すだけ。
func DemoAddress() Address {
	return Address{RecipientName: "デモ 買い手（相手役）", PostalCode: "100-0001", Prefecture: "東京都", City: "千代田区", Street: "千代田1-1（デモ用の見本の住所です）", Phone: "03-0000-0000"}
}

// DefaultBuyerAddress は、まだ住所を登録していない人に最初から入れておく、デモ用の見本の住所（12/7 決定）。
// 決済はデモなので、登録の手間をなくし、そのまま購入まで進めるようにする。宛名は表示名（なければ「デモ 利用者」）。
func DefaultBuyerAddress(displayName string) Address {
	name := strings.TrimSpace(displayName)
	if name == "" {
		name = "デモ 利用者"
	}
	return Address{RecipientName: name, PostalCode: "100-0001", Prefecture: "東京都", City: "千代田区", Street: "千代田1-1（デモ用の見本の住所です）", Phone: "03-0000-0000"}
}

// DefaultPaymentBrand・DefaultPaymentLast4 は、まだ支払い方法を登録していない人に最初から入れておく、デモ用のカード（番号は持たない）。
const (
	DefaultPaymentBrand = "VISA"
	DefaultPaymentLast4 = "4242"
)

// PaymentMethod は、いつも使う支払い方法。カード番号は持たない。
type PaymentMethod string

const (
	PayCard        PaymentMethod = "card"
	PayConvenience PaymentMethod = "convenience"
	PayBank        PaymentMethod = "bank"
	PayCarrier     PaymentMethod = "carrier"
)

// CardBrands は、カードの会社の選択肢。
var CardBrands = []string{"VISA", "Mastercard", "JCB", "American Express", "Diners Club"}

var last4Re = regexp.MustCompile(`^\d{4}$`)

// PaymentLabel は、支払い方法の表示名を作る。カードは会社名と下4桁だけを受け取る（番号そのものは受け取らない）。
func PaymentLabel(m PaymentMethod, brand, last4 string) (string, error) {
	switch m {
	case PayCard:
		ok := false
		for _, b := range CardBrands {
			ok = ok || b == brand
		}
		if !ok {
			return "", PersonalError{"brand", "カードの会社を選んでください"}
		}
		if !last4Re.MatchString(last4) {
			return "", PersonalError{"last4", "カード番号の下4桁を数字で入力してください"}
		}
		return brand + " ・・・・" + last4, nil
	case PayConvenience:
		return "コンビニ払い", nil
	case PayBank:
		return "銀行振込", nil
	case PayCarrier:
		return "キャリア決済", nil
	}
	return "", PersonalError{"method", "支払い方法を選んでください"}
}

// ShippingMethod は配送方法。
type ShippingMethod string

// ShippingMethods は配送方法の選択肢。
var ShippingMethods = []ShippingMethod{"undecided", "yupacket", "nekopos", "compact", "takkyubin", "letterpack", "teikei"}

// Valid は決まった値かどうか。
func (m ShippingMethod) Valid() bool {
	for _, x := range ShippingMethods {
		if x == m {
			return true
		}
	}
	return false
}

// ShippingPayer は送料の負担（出品者負担か、着払い＝購入者負担か）。
type ShippingPayer string

const (
	PayerSeller ShippingPayer = "seller"
	PayerBuyer  ShippingPayer = "buyer"
)

// Valid は決まった値かどうか。
func (p ShippingPayer) Valid() bool { return p == PayerSeller || p == PayerBuyer }

// FeePercent は販売手数料の率（%）。
const FeePercent = 5

// SalesFee は、商品代金から販売手数料（1円未満は切り捨て）と販売利益（送料を引く前）を出す。
func SalesFee(price uint32) (fee, profit uint32) {
	fee = price * FeePercent / 100
	return fee, price - fee
}

// ShipStage は配送の状況。
type ShipStage string

const (
	StageAwaiting  ShipStage = "awaiting"         // 発送待ち
	StageShipped   ShipStage = "shipped"          // 発送済み
	StageInTransit ShipStage = "in_transit"       // 発送中（運ばれている）
	StageOutForDel ShipStage = "out_for_delivery" // 配達中
	StageDelivered ShipStage = "delivered"        // 配達済み（購入者が受け取った）
	StageCancelled ShipStage = "cancelled"        // 取り消し
)

// StageOf は配送の状況。配送会社とはつながないので、発送してからの時間で「発送中」「配達中」に進める（step ごと）。
// 「配達済み」は、購入者が受け取りを押したとき。
func StageOf(status OrderStatus, shippedAt *time.Time, now time.Time, step time.Duration) ShipStage {
	switch status {
	case OrderCancelled:
		return StageCancelled
	case OrderDelivered:
		return StageDelivered
	case OrderShipped:
		if shippedAt == nil {
			return StageShipped
		}
		switch d := now.Sub(*shippedAt); {
		case d >= 2*step:
			return StageOutForDel
		case d >= step:
			return StageInTransit
		}
		return StageShipped
	}
	return StageAwaiting
}

// MaxCancelReason は、キャンセルの理由の最大の文字数。
const MaxCancelReason = 500

// TradeRepository は、取引の画面とマイページの住所・支払い方法の読み書き。
type TradeRepository interface {
	Address(ctx context.Context, userID uint64) (*Address, error)
	SetAddress(ctx context.Context, userID uint64, a Address) error
	Payment(ctx context.Context, userID uint64) (method PaymentMethod, label string, err error)
	SetPayment(ctx context.Context, userID uint64, method PaymentMethod, label string) error
	// FindOrder は取引（見つからなければ ErrNotFound）。
	FindOrder(ctx context.Context, id uint64) (Order, error)
	// Receive は、購入者が受け取った（発送済みのときだけ。違えば ErrConflict）。預かった代金は出品者の売上になる。出品者に知らせる。
	Receive(ctx context.Context, orderID, buyerID uint64) error
	// RequestCancel は、取引の取り消しを申請する（受け取りの前で、申請中でないとき。違えば ErrConflict）。相手に知らせる。
	// 申請中でも、下の「すぐ成立する」場合だけは受け付ける。
	// 購入者の申請で、未発送のまま発送の期限を過ぎていれば（CancelIsImmediate）、相手の回答を待たずに成立させる
	// （返金、商品と探しものを募集中に戻す、双方にお知らせ）。そのとき immediate=true。
	RequestCancel(ctx context.Context, orderID uint64, by Side, code CancelReasonCode, reason string, now time.Time) (immediate bool, err error)
	// Rate は、当事者（raterID）が取引の相手を評価する。当事者でなければ ErrNotFound、
	// まだ受け取り済みでなければ ErrNotDelivered、受け付けが終わっていれば（RatingOpen でなければ）ErrRatingClosed、
	// もう評価していれば ErrAlreadyRated。
	Rate(ctx context.Context, orderID, raterID uint64, r Rating, now time.Time) error
	// RatingBy は、raterID の人がこの取引で相手に付けた評価（まだなら nil）。公開してよいかは呼ぶ側が確かめる。
	RatingBy(ctx context.Context, orderID, raterID uint64) (*Rating, error)
	// AutoComplete は、発送済みで取り消しの申請が出ていない取引を、受け取り済みにする（代金は出品者の売上になる）。
	// 双方に知らせる。状態が違えば何もしない（ok=false）。
	AutoComplete(ctx context.Context, orderID uint64) (ok bool, err error)
	// RespondCancel は、相手の申請に答える。approve なら取引を取り消して返金済みにし、商品と探しものをまた相手を探す状態に戻す。
	RespondCancel(ctx context.Context, orderID uint64, by Side, approve bool) error
	// UnansweredCancels は、答えを待たずに成立させてよい取り消しの申請（CancelSettlesWithoutAnswer）が出ている取引を、古い順に limit 件まで。
	UnansweredCancels(ctx context.Context, now time.Time, limit int) ([]uint64, error)
	// SettleUnansweredCancel は、その取引の申請が、いまも答えのないまま CancelSettlesWithoutAnswer に当たれば、取り消しを成立させる
	// （返金、商品と探しものを戻す、双方にお知らせ）。当たらなければ何もしない（ok=false）。
	SettleUnansweredCancel(ctx context.Context, orderID uint64, now time.Time) (ok bool, err error)
}
