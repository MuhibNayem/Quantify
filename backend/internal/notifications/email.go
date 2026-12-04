package notifications

import (
	"fmt"
	"inventory/backend/internal/config"
	"mime"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

func SendEmail(cfg *config.Config, to, subject, body string) error {
	if cfg.SMTPHost == "" {
		return fmt.Errorf("SMTP host not configured")
	}

	var auth smtp.Auth
	if cfg.SMTPUser != "" || cfg.SMTPPass != "" {
		auth = smtp.PlainAuth("", cfg.SMTPUser, cfg.SMTPPass, cfg.SMTPHost)
	}

	msg := []byte("To: " + to + "\r\n" +
		"Subject: " + subject + "\r\n" +
		"\r\n" +
		body + "\r\n")

	addr := fmt.Sprintf("%s:%d", cfg.SMTPHost, cfg.SMTPPort)

	return smtp.SendMail(addr, auth, cfg.SMTPSender, []string{to}, msg)
}

// SendHTMLEmail sends a multipart (plain text + HTML) message. Recipients must
// be plain addresses; subject newlines are stripped to prevent header injection.
func SendHTMLEmail(cfg *config.Config, to []string, subject, textBody, htmlBody string) error {
	if cfg.SMTPHost == "" {
		return fmt.Errorf("SMTP host not configured")
	}
	if len(to) == 0 {
		return fmt.Errorf("no recipients")
	}
	clean := make([]string, 0, len(to))
	for _, addr := range to {
		a, err := mail.ParseAddress(strings.TrimSpace(addr))
		if err != nil {
			return fmt.Errorf("invalid recipient %q", addr)
		}
		clean = append(clean, a.Address)
	}
	subject = strings.NewReplacer("\r", " ", "\n", " ").Replace(subject)
	sender := cfg.SMTPSender
	if sender == "" {
		sender = "reports@quantify.local"
	}
	boundary := fmt.Sprintf("qtf-%d", time.Now().UnixNano())
	var b strings.Builder
	b.WriteString("From: " + sender + "\r\n")
	b.WriteString("To: " + strings.Join(clean, ", ") + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", subject) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: multipart/alternative; boundary=" + boundary + "\r\n\r\n")
	b.WriteString("--" + boundary + "\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + textBody + "\r\n")
	b.WriteString("--" + boundary + "\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" + htmlBody + "\r\n")
	b.WriteString("--" + boundary + "--\r\n")

	var auth smtp.Auth
	if cfg.SMTPUser != "" || cfg.SMTPPass != "" {
		auth = smtp.PlainAuth("", cfg.SMTPUser, cfg.SMTPPass, cfg.SMTPHost)
	}
	addr := fmt.Sprintf("%s:%d", cfg.SMTPHost, cfg.SMTPPort)
	return smtp.SendMail(addr, auth, sender, clean, []byte(b.String()))
}
