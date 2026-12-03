// Package mail はメールの送り口（domain.Mailer の実装）。
// SMTP の設定があれば SMTP で送り、なければログに出すだけにする（ローカル開発・送り方を決める前）。
package mail

import (
	"context"
	"fmt"
	"log/slog"
	"mime"
	"net"
	netmail "net/mail"
	"net/smtp"
	"strings"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// SMTP は SMTP（STARTTLS）で送る。Gmail なら smtp.gmail.com:587 とアプリパスワード。
type SMTP struct {
	Host     string
	Port     string
	User     string
	Password string // Secret Manager から環境変数で渡す。コードやリポジトリには書かない
	From     string
}

// Send はメールを1通送る。
func (s *SMTP) Send(_ context.Context, to string, m domain.Mail) error {
	if strings.ContainsAny(to, "\r\n") {
		return fmt.Errorf("invalid address")
	}
	var b strings.Builder
	from := s.From
	if a, err := netmail.ParseAddress(s.From); err == nil && a.Name != "" {
		from = (&netmail.Address{Name: a.Name, Address: a.Address}).String() // 表示名を正しく書き直す
	}
	fmt.Fprintf(&b, "From: %s\r\n", from)
	fmt.Fprintf(&b, "To: %s\r\n", to)
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.BEncoding.Encode("UTF-8", m.Subject))
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(strings.ReplaceAll(m.Body, "\n", "\r\n"))
	// From は「wanted <アドレス>」の形でもよい。送信の封筒にはアドレスだけを使う
	envelope := s.From
	if a, err := netmail.ParseAddress(s.From); err == nil {
		envelope = a.Address
	}
	auth := smtp.PlainAuth("", s.User, s.Password, s.Host)
	return smtp.SendMail(net.JoinHostPort(s.Host, s.Port), auth, envelope, []string{to}, []byte(b.String()))
}

// Log は送らずにログに出すだけ（宛先は出さない）。
type Log struct{}

// Send はログに出す。
func (Log) Send(ctx context.Context, _ string, m domain.Mail) error {
	slog.InfoContext(ctx, "mail (not sent: SMTP is not configured)", "subject", m.Subject)
	return nil
}

// Address は From のアドレスの部分（試しの送信の送り先に使う）。
func Address(from string) string {
	if a, err := netmail.ParseAddress(from); err == nil {
		return a.Address
	}
	return from
}
