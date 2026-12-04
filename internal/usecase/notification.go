package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// NotificationUsecase はお知らせとメール通知。
type NotificationUsecase struct {
	notes   domain.NotificationRepository
	users   domain.UserRepository
	mailer  domain.Mailer
	baseURL string // メールに入れるアプリのURL（APP_BASE_URL）
	enabled bool   // メール通知（FEATURE_EMAIL）
}

// NewNotificationUsecase を作る。
func NewNotificationUsecase(notes domain.NotificationRepository, users domain.UserRepository, mailer domain.Mailer, baseURL string, emailEnabled bool) *NotificationUsecase {
	return &NotificationUsecase{notes: notes, users: users, mailer: mailer, baseURL: strings.TrimRight(baseURL, "/"), enabled: emailEnabled}
}

// List は自分のお知らせ（新しい順・最大50件）。
func (u *NotificationUsecase) List(ctx context.Context, user domain.User) ([]domain.Notification, error) {
	return u.notes.List(ctx, user.ID, 50)
}

// Unread は未読の数。
func (u *NotificationUsecase) Unread(ctx context.Context, user domain.User) (int, error) {
	return u.notes.Unread(ctx, user.ID)
}

// MarkAllRead はすべて既読にする。
func (u *NotificationUsecase) MarkAllRead(ctx context.Context, user domain.User) error {
	return u.notes.MarkAllRead(ctx, user.ID)
}

// LinkFor は、お知らせから開く画面のパス。
func LinkFor(n domain.Notification) string {
	switch n.Type {
	case domain.NotifyMessage:
		return fmt.Sprintf("/messages/%d", n.RefID)
	case domain.NotifySold, domain.NotifyPurchased, domain.NotifyShipped, domain.NotifyDelivered, domain.NotifyCancelAsked, domain.NotifyCancelled, domain.NotifyCancelDenied:
		return fmt.Sprintf("/orders/%d", n.RefID)
	case domain.NotifyAgreed:
		return fmt.Sprintf("/negotiations/%d/review", n.RefID)
	default:
		return fmt.Sprintf("/negotiations/%d", n.RefID)
	}
}

// SendEmail は、お知らせ1件をメールで送る（send_email の job）。送ったら記録し、二重には送らない。
func (u *NotificationUsecase) SendEmail(ctx context.Context, notificationID uint64) error {
	n, err := u.notes.Find(ctx, notificationID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if n.EmailedAt != nil || !u.enabled {
		return nil
	}
	user, err := u.users.FindByID(ctx, n.UserID)
	if err != nil {
		return err
	}
	// テスト用アカウントと、実在しない例示用のアドレス（〜.example）には送らない
	if user.IsDemo || !user.EmailNotify || user.Email == "" || strings.HasSuffix(strings.ToLower(user.Email), ".example") {
		return nil
	}
	if err := u.mailer.Send(ctx, user.Email, domain.MailFor(n.Type, u.baseURL+LinkFor(n), user.NotifyLang)); err != nil {
		return err
	}
	return u.notes.MarkEmailed(ctx, n.ID)
}
