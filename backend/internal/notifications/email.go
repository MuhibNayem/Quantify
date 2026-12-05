package notifications

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"inventory/backend/internal/config"
	"mime"
	"mime/quotedprintable"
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

	sender := strings.TrimSpace(cfg.SMTPSender)
	if sender == "" {
		sender = strings.TrimSpace(cfg.SMTPUser)
	}

	msg := []byte("From: " + sender + "\r\n" +
		"To: " + to + "\r\n" +
		"Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n" +
		"Message-ID: " + buildMessageID(sender) + "\r\n" +
		"Subject: " + mime.QEncoding.Encode("utf-8", sanitizeHeader(subject)) + "\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n\r\n" +
		body + "\r\n")

	addr := fmt.Sprintf("%s:%d", cfg.SMTPHost, cfg.SMTPPort)

	return smtp.SendMail(addr, auth, sender, []string{to}, msg)
}

// SendHTMLEmail sends a standards-compliant multipart (plain text + HTML) message
// using cfg.SMTPSender as the sender address.
func SendHTMLEmail(cfg *config.Config, to []string, subject, textBody, htmlBody string) error {
	return SendHTMLEmailFrom(cfg, "", cfg.SMTPSender, to, subject, textBody, htmlBody)
}

// SendHTMLEmailFrom sends an RFC 5322 / MIME quoted-printable multipart email with
// explicit From display name & verified sender address, Date, Message-ID, and Reply-To.
func SendHTMLEmailFrom(cfg *config.Config, fromName, fromAddr string, to []string, subject, textBody, htmlBody string) error {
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

	envelopeFrom := strings.TrimSpace(fromAddr)
	if envelopeFrom == "" {
		envelopeFrom = strings.TrimSpace(cfg.SMTPSender)
	}
	if envelopeFrom == "" {
		envelopeFrom = strings.TrimSpace(cfg.SMTPUser)
	}
	parsedFrom, err := mail.ParseAddress(envelopeFrom)
	if err != nil {
		return fmt.Errorf("invalid sender address %q", envelopeFrom)
	}
	envelopeFrom = parsedFrom.Address

	fromHeader := (&mail.Address{
		Name:    sanitizeHeader(strings.TrimSpace(fromName)),
		Address: envelopeFrom,
	}).String()

	subject = sanitizeHeader(subject)
	boundary := fmt.Sprintf("qtf-%s", randomHex(12))

	qpText := encodeQuotedPrintable(textBody)
	qpHTML := encodeQuotedPrintable(htmlBody)

	var b strings.Builder
	b.WriteString("From: " + fromHeader + "\r\n")
	b.WriteString("Reply-To: " + fromHeader + "\r\n")
	b.WriteString("To: " + strings.Join(clean, ", ") + "\r\n")
	b.WriteString("Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("Message-ID: " + buildMessageID(envelopeFrom) + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", subject) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: multipart/alternative; boundary=\"" + boundary + "\"\r\n\r\n")

	b.WriteString("--" + boundary + "\r\n")
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	b.WriteString("Content-Transfer-Encoding: quoted-printable\r\n\r\n")
	b.WriteString(qpText + "\r\n\r\n")

	b.WriteString("--" + boundary + "\r\n")
	b.WriteString("Content-Type: text/html; charset=utf-8\r\n")
	b.WriteString("Content-Transfer-Encoding: quoted-printable\r\n\r\n")
	b.WriteString(qpHTML + "\r\n\r\n")

	b.WriteString("--" + boundary + "--\r\n")

	var auth smtp.Auth
	if cfg.SMTPUser != "" || cfg.SMTPPass != "" {
		auth = smtp.PlainAuth("", cfg.SMTPUser, cfg.SMTPPass, cfg.SMTPHost)
	}
	addr := fmt.Sprintf("%s:%d", cfg.SMTPHost, cfg.SMTPPort)
	return smtp.SendMail(addr, auth, envelopeFrom, clean, []byte(b.String()))
}

func sanitizeHeader(v string) string {
	return strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(v))
}

func encodeQuotedPrintable(in string) string {
	var buf bytes.Buffer
	w := quotedprintable.NewWriter(&buf)
	_, _ = w.Write([]byte(in))
	_ = w.Close()
	return buf.String()
}

func randomHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func buildMessageID(sender string) string {
	domain := "quantify.local"
	if idx := strings.LastIndex(sender, "@"); idx != -1 && idx+1 < len(sender) {
		domain = sender[idx+1:]
	}
	return fmt.Sprintf("<%d.%s@%s>", time.Now().UnixNano(), randomHex(6), domain)
}
