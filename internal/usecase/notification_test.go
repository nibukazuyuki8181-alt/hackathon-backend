package usecase

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

type memNotes struct {
	rows map[uint64]domain.Notification
}

func (m *memNotes) List(context.Context, uint64, int) ([]domain.Notification, error) { return nil, nil }
func (m *memNotes) Unread(context.Context, uint64) (int, error)                      { return 0, nil }
func (m *memNotes) MarkAllRead(context.Context, uint64) error                        { return nil }
func (m *memNotes) Find(_ context.Context, id uint64) (domain.Notification, error) {
	n, ok := m.rows[id]
	if !ok {
		return n, domain.ErrNotFound
	}
	return n, nil
}
func (m *memNotes) MarkEmailed(_ context.Context, id uint64) error {
	n := m.rows[id]
	now := time.Now()
	n.EmailedAt = &now
	m.rows[id] = n
	return nil
}

type memMailer struct {
	sent []domain.Mail
	to   []string
}

func (m *memMailer) Send(_ context.Context, to string, mail domain.Mail) error {
	m.sent, m.to = append(m.sent, mail), append(m.to, to)
	return nil
}

func TestSendEmail(t *testing.T) {
	users := newFakeUsers()
	normal, _ := users.Create(context.Background(), domain.User{FirebaseUID: "a", Email: "a@example.com", DisplayName: "a"})
	demo, _ := users.Create(context.Background(), domain.User{FirebaseUID: "d", Email: "demo@example.com", DisplayName: "d", IsDemo: true})
	off, _ := users.Create(context.Background(), domain.User{FirebaseUID: "o", Email: "off@example.com", DisplayName: "o"})
	_ = users.SetEmailNotify(context.Background(), off.ID, false)
	fake, _ := users.Create(context.Background(), domain.User{FirebaseUID: "x", Email: "x@wanted.example", DisplayName: "x"})
	notes := &memNotes{rows: map[uint64]domain.Notification{
		1: {ID: 1, UserID: normal.ID, Type: domain.NotifyAgreed, RefID: 7},
		2: {ID: 2, UserID: demo.ID, Type: domain.NotifyAgreed, RefID: 7},
		3: {ID: 3, UserID: off.ID, Type: domain.NotifyAgreed, RefID: 7},
		4: {ID: 4, UserID: fake.ID, Type: domain.NotifyAgreed, RefID: 7},
	}}
	mailer := &memMailer{}
	uc := NewNotificationUsecase(notes, users, mailer, "https://app.example/", true)
	ctx := context.Background()
	// 同じお知らせを2回処理しても1通だけ。デモ用・メールを止めた人・例示用のアドレスには送らない
	for _, id := range []uint64{1, 1, 2, 3, 4} {
		if err := uc.SendEmail(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if len(mailer.sent) != 1 || mailer.to[0] != "a@example.com" {
		t.Fatalf("sent = %+v to %v", mailer.sent, mailer.to)
	}
	if !strings.Contains(mailer.sent[0].Body, "https://app.example/negotiations/7/review") || !strings.Contains(mailer.sent[0].Subject, "金額がまとまり、候補に加わりました") {
		t.Errorf("mail = %+v", mailer.sent[0])
	}
}
