package usecase

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// ConversationUsecase はメッセージ（M4）。金額がまとまった2人だけが読み書きできる。
type ConversationUsecase struct {
	convs domain.ConversationRepository
	users domain.UserRepository
	// profile は、相手に見せてよいプロフィールを組み立てる（取引・交渉の画面と同じもの。NegotiationUsecase.Profile）
	profile func(ctx context.Context, userID uint64) (domain.PublicProfile, error)
}

// NewConversationUsecase を作る。
func NewConversationUsecase(convs domain.ConversationRepository, users domain.UserRepository) *ConversationUsecase {
	return &ConversationUsecase{convs: convs, users: users}
}

// WithProfile は、相手のプロフィール（Partner）の組み立てを足す。
func (u *ConversationUsecase) WithProfile(profile func(ctx context.Context, userID uint64) (domain.PublicProfile, error)) *ConversationUsecase {
	u.profile = profile
	return u
}

var (
	errConvNotFound = domain.NewError(domain.KindNotFound, "not_found", "メッセージが見つかりません")
	errConvClosed   = domain.NewError(domain.KindConflict, "conversation_closed", "この取引は終わったため、メッセージは送れません")
	// errNoProfile は、組み立て（WithProfile）がないとき
	errNoProfile = errors.New("conversation usecase: profile is not set")
)

// ConversationView は会話の一覧の1行。
type ConversationView struct {
	Conversation domain.Conversation
	Role         domain.Side
	PartnerName  string
	PartnerID    uint64
	// PartnerAvatar は、相手のアイコン写真のオブジェクト名（なければ空）
	PartnerAvatar string
}

func (u *ConversationUsecase) view(ctx context.Context, user domain.User, c domain.Conversation) (ConversationView, error) {
	role, partner := domain.SideBuyer, c.SellerID
	if c.SellerID == user.ID {
		role, partner = domain.SideSeller, c.BuyerID
	}
	p, err := u.users.FindByID(ctx, partner)
	if err != nil {
		return ConversationView{}, err
	}
	if role == domain.SideSeller && c.OrderID == 0 {
		// 出品者には、購入が確定するまで、まとまった金額を見せない（売れたときに初めて分かる）
		c.Price = nil
	}
	return ConversationView{Conversation: c, Role: role, PartnerName: p.DisplayName, PartnerID: partner, PartnerAvatar: p.AvatarName}, nil
}

// Get は会話。当事者以外（と、出品者に見せない会話。domain.Conversation.VisibleTo）は「見つからない」と同じにする。
func (u *ConversationUsecase) Get(ctx context.Context, user domain.User, id uint64) (ConversationView, error) {
	c, err := u.convs.Find(ctx, id)
	if errors.Is(err, domain.ErrNotFound) || (err == nil && !c.VisibleTo(user.ID)) {
		return ConversationView{}, errConvNotFound
	}
	if err != nil {
		return ConversationView{}, err
	}
	return u.view(ctx, user, c)
}

// Partner は、会話の相手の、見せてよいプロフィール（表示名・ひとこと・アイコン・もらった評価。メールアドレスや本名は入らない）。
// 当事者以外は「見つからない」と同じにする。
func (u *ConversationUsecase) Partner(ctx context.Context, user domain.User, id uint64) (domain.PublicProfile, error) {
	if u.profile == nil {
		return domain.PublicProfile{}, errNoProfile
	}
	c, err := u.convs.Find(ctx, id)
	if errors.Is(err, domain.ErrNotFound) || (err == nil && !c.VisibleTo(user.ID)) {
		return domain.PublicProfile{}, errConvNotFound
	}
	if err != nil {
		return domain.PublicProfile{}, err
	}
	partner := c.SellerID
	if c.SellerID == user.ID {
		partner = c.BuyerID
	}
	return u.profile(ctx, partner)
}

// List は自分の会話。
func (u *ConversationUsecase) List(ctx context.Context, user domain.User) ([]ConversationView, error) {
	cs, err := u.convs.ListByUser(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	out := make([]ConversationView, 0, len(cs))
	for _, c := range cs {
		if !c.VisibleTo(user.ID) {
			continue // 出品者には、購入者がまだ何も送っていない購入の前の会話を見せない
		}
		v, err := u.view(ctx, user, c)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Messages は、afterID より新しいメッセージ（定期更新で使う）。読み込んだら、その会話の新着メッセージのお知らせを既読にする。
func (u *ConversationUsecase) Messages(ctx context.Context, user domain.User, id, afterID uint64) ([]domain.Message, error) {
	if _, err := u.Get(ctx, user, id); err != nil {
		return nil, err
	}
	ms, err := u.convs.Messages(ctx, id, afterID, 200)
	if err != nil {
		return nil, err
	}
	if err := u.convs.MarkRead(ctx, id, user.ID); err != nil {
		return nil, err
	}
	return ms, nil
}

// Send はメッセージを送る（1〜1000文字）。取引がまとまらずに終わった会話には送れない。
func (u *ConversationUsecase) Send(ctx context.Context, user domain.User, id uint64, body string) (domain.Message, error) {
	v, err := u.Get(ctx, user, id)
	if err != nil {
		return domain.Message{}, err
	}
	if !v.Conversation.Open() {
		return domain.Message{}, errConvClosed
	}
	body = strings.TrimSpace(body)
	if body == "" || utf8.RuneCountInString(body) > domain.MaxMessageBody {
		return domain.Message{}, domain.NewError(domain.KindBadRequest, "invalid_body", "メッセージは1〜1000文字で入力してください")
	}
	// 連絡先の交換と、アプリの外での支払いの話は、送る前に止める（保存しない）
	if reason, blocked := domain.CheckMessage(body); blocked {
		return domain.Message{}, domain.MessageBlockedError(reason)
	}
	return u.convs.Send(ctx, domain.Message{ConversationID: id, SenderID: user.ID, Body: body})
}
