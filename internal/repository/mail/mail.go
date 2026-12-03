// Package mail はメールの送り口（domain.Mailer の実装）。
// SMTP の設定があれば SMTP で送り、なければログに出すだけにする（ローカル開発・送り方を決める前）。
package mail

import (
	"context"
	"fmt"
	"log/slog"
	"mime"
	"net"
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
	fmt.Fprintf(&b, "From: %s\r\n", s.From)
	fmt.Fprintf(&b, "To: %s\r\n", to)
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.BEncoding.Encode("UTF-8", m.Subject))
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(strings.ReplaceAll(m.Body, "\n", "\r\n"))
	auth := smtp.PlainAuth("", s.User, s.Password, s.Host)
	return smtp.SendMail(net.JoinHostPort(s.Host, s.Port), auth, s.From, []string{to}, []byte(b.String()))
}

// Log は送らずにログに出すだけ（宛先は出さない）。
type Log struct{}

// Send はログに出す。
func (Log) Send(ctx context.Context, _ string, m domain.Mail) error {
	slog.InfoContext(ctx, "mail (not sent: SMTP is not configured)", "subject", m.Subject)
	return nil
}
