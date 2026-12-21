package email

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log"
	"mime"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// DefaultFromName is the display name for mail that names no department.
const DefaultFromName = "Admin Pack"

// InlineImage represents an inline MIME attachment referenced by cid:<CID> in HTML emails.
type InlineImage struct {
	CID         string
	ContentType string
	Data        []byte
}

// SenderConfig holds optional per-department SMTP and header overrides.
type SenderConfig struct {
	Host         string
	Port         int
	Username     string
	Password     string
	From         string
	ReplyTo      string
	InlineImages []InlineImage
}

// EmailSender defines the interface for sending emails
type EmailSender interface {
	// SendEmail sends from the platform's default sender name.
	SendEmail(to []string, subject, body string, isHTML bool) error
	// SendEmailFrom sends with fromName as the display name, so a department's
	// mail shows the department's name.
	SendEmailFrom(fromName string, to []string, subject, body string, isHTML bool) error
}

// DepartmentEmailSender is optionally implemented by senders that support
// per-department From, Reply-To, and SMTP credential overrides.
type DepartmentEmailSender interface {
	SendEmailWithConfig(fromName string, cfg SenderConfig, to []string, subject, body string, isHTML bool) error
}

// SendForDepartment sends an email using the department's own sender email and
// optional SMTP credentials when supported, falling back to SendEmailFrom.
func SendForDepartment(sender EmailSender, fromName, deptEmail string, override *SenderConfig, to []string, subject, body string, isHTML bool) error {
	if ds, ok := sender.(DepartmentEmailSender); ok {
		var cfg SenderConfig
		if override != nil {
			cfg = *override
		}
		if cfg.From == "" {
			cfg.From = strings.TrimSpace(deptEmail)
		}
		if cfg.ReplyTo == "" {
			cfg.ReplyTo = strings.TrimSpace(deptEmail)
		}
		return ds.SendEmailWithConfig(fromName, cfg, to, subject, body, isHTML)
	}
	return sender.SendEmailFrom(fromName, to, subject, body, isHTML)
}

// SMTPSender implements EmailSender using standard SMTP
type SMTPSender struct {
	host     string
	port     int
	username string
	password string
	from     string
	useMock  bool
}

// NewSMTPSender creates a new SMTPSender
func NewSMTPSender(host string, port int, username, password, from string, useMock bool) *SMTPSender {
	return &SMTPSender{
		host:     host,
		port:     port,
		username: username,
		password: password,
		from:     from,
		useMock:  useMock,
	}
}

// SendEmail sends an email to the specified recipients
func (s *SMTPSender) SendEmail(to []string, subject, body string, isHTML bool) error {
	return s.SendEmailFrom(DefaultFromName, to, subject, body, isHTML)
}

// SendEmailFrom sends an email to the specified recipients, with fromName as
// the display name in the From header.
func (s *SMTPSender) SendEmailFrom(fromName string, to []string, subject, body string, isHTML bool) error {
	return s.SendEmailWithConfig(fromName, SenderConfig{}, to, subject, body, isHTML)
}

// SendEmailWithConfig sends an email using any non-empty per-department overrides
// over the global SMTPSender defaults.
func (s *SMTPSender) SendEmailWithConfig(fromName string, cfg SenderConfig, to []string, subject, body string, isHTML bool) error {
	if s.useMock {
		log.Print("[mock-email] simulated email; no SMTP request")
		return nil
	}

	host := s.host
	if strings.TrimSpace(cfg.Host) != "" {
		host = strings.TrimSpace(cfg.Host)
	}
	port := s.port
	if cfg.Port > 0 {
		port = cfg.Port
	}
	username := s.username
	password := s.password
	if strings.TrimSpace(cfg.Username) != "" {
		username = strings.TrimSpace(cfg.Username)
		if cfg.Password != "" {
			password = cfg.Password
		}
	}
	from := s.from
	if strings.TrimSpace(cfg.From) != "" {
		from = strings.TrimSpace(cfg.From)
	} else if strings.TrimSpace(cfg.Username) != "" && strings.Contains(cfg.Username, "@") {
		from = strings.TrimSpace(cfg.Username)
	}

	header := make(map[string]string)

	header["From"] = formatFrom(fromName, from)
	if strings.TrimSpace(cfg.ReplyTo) != "" {
		header["Reply-To"] = strings.TrimSpace(cfg.ReplyTo)
	}
	header["To"] = strings.Join(to, ", ")
	header["Subject"] = mime.QEncoding.Encode("utf-8", strings.NewReplacer("\r", " ", "\n", " ").Replace(subject))

	var msgBuf bytes.Buffer
	if isHTML && len(cfg.InlineImages) > 0 {
		var rnd [12]byte
		_, _ = rand.Read(rnd[:])
		boundary := "aces_rel_" + hex.EncodeToString(rnd[:])
		header["MIME-Version"] = "1.0"
		header["Content-Type"] = fmt.Sprintf("multipart/related; boundary=\"%s\"", boundary)
		for k, v := range header {
			fmt.Fprintf(&msgBuf, "%s: %s\r\n", k, v)
		}
		fmt.Fprintf(&msgBuf, "\r\n--%s\r\n", boundary)
		msgBuf.WriteString("Content-Type: text/html; charset=\"utf-8\"\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
		msgBuf.WriteString(body)
		msgBuf.WriteString("\r\n")
		for _, img := range cfg.InlineImages {
			if len(img.Data) == 0 || img.CID == "" {
				continue
			}
			ct := img.ContentType
			if ct == "" {
				ct = "image/png"
			}
			fmt.Fprintf(&msgBuf, "--%s\r\n", boundary)
			fmt.Fprintf(&msgBuf, "Content-Type: %s\r\n", ct)
			msgBuf.WriteString("Content-Transfer-Encoding: base64\r\n")
			fmt.Fprintf(&msgBuf, "Content-ID: <%s>\r\n", img.CID)
			msgBuf.WriteString("Content-Disposition: inline\r\n\r\n")
			encoded := base64.StdEncoding.EncodeToString(img.Data)
			for i := 0; i < len(encoded); i += 76 {
				end := i + 76
				if end > len(encoded) {
					end = len(encoded)
				}
				msgBuf.WriteString(encoded[i:end] + "\r\n")
			}
		}
		fmt.Fprintf(&msgBuf, "--%s--\r\n", boundary)
	} else {
		if isHTML {
			header["MIME-Version"] = "1.0"
			header["Content-Type"] = "text/html; charset=\"utf-8\""
		} else {
			header["Content-Type"] = "text/plain; charset=\"utf-8\""
		}
		for k, v := range header {
			fmt.Fprintf(&msgBuf, "%s: %s\r\n", k, v)
		}
		msgBuf.WriteString("\r\n" + body)
	}
	message := msgBuf.String()

	var auth smtp.Auth
	if username != "" {
		auth = smtp.PlainAuth("", username, password, host)
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))

	// Bound all SMTP operations below the delivery lease. A worker restart
	// can retry an ambiguous SMTP acceptance; SMTP is at-least-once, not exactly-once.
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	var conn net.Conn
	var err error
	if port == 465 {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{MinVersion: tls.VersionTLS12, ServerName: host})
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("SMTP connection failed: %w", err)
	}
	defer conn.Close()
	if err = conn.SetDeadline(time.Now().Add(15 * time.Second)); err != nil {
		return err
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer client.Close()
	if port != 465 {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err = client.StartTLS(&tls.Config{MinVersion: tls.VersionTLS12, ServerName: host}); err != nil {
				return err
			}
		} else if host != "localhost" && host != "127.0.0.1" {
			return fmt.Errorf("SMTP server must support TLS")
		}
	}
	if auth != nil {
		if err = client.Auth(auth); err != nil {
			return err
		}
	}
	if err = client.Mail(from); err != nil {
		return err
	}
	for _, recipient := range to {
		if err = client.Rcpt(recipient); err != nil {
			return err
		}
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err = w.Write([]byte(message)); err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	return client.Quit()

}

// quotedNameEscaper escapes a display name for use inside a quoted-string.
var quotedNameEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

// formatFrom builds a From header value. The display name is quoted, and it is
// RFC 2047-encoded when it is not ASCII.
func formatFrom(name, addr string) string {
	name = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(name))
	if name == "" {
		name = DefaultFromName
	}
	for i := 0; i < len(name); i++ {
		if name[i] >= 0x80 {
			return mime.QEncoding.Encode("utf-8", name) + " <" + addr + ">"
		}
	}
	return "\"" + quotedNameEscaper.Replace(name) + "\" <" + addr + ">"
}

// Mock lets delivery reporting distinguish simulation from SMTP acceptance.
func (s *SMTPSender) Mock() bool { return s.useMock }
