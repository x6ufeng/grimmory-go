// Package mail sends a book file as an email attachment (Kindle / SMTP).
package mail

import (
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"net"
	"net/smtp"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Provider is an SMTP account used to send books.
type Provider struct {
	Host        string
	Port        int
	Username    string
	Password    string
	FromAddress string
	Auth        bool
	STARTTLS    bool
}

// Message is a book-as-attachment email.
type Message struct {
	To       []string
	Subject  string
	Body     string
	FilePath string
	FileName string
}

func hasCRLF(s string) bool {
	return strings.ContainsAny(s, "\r\n")
}

func stripCRLF(s string) string {
	r := strings.NewReplacer("\r", "", "\n", "")
	return r.Replace(s)
}

// Send delivers msg via p.
func Send(p Provider, msg Message) error {
	if p.Host == "" || p.Port == 0 {
		return fmt.Errorf("SMTP host and port are required")
	}
	if len(msg.To) == 0 {
		return fmt.Errorf("at least one recipient is required")
	}
	from := p.FromAddress
	if from == "" {
		from = p.Username
	}
	if from == "" {
		return fmt.Errorf("from address is required")
	}
	if hasCRLF(from) {
		return fmt.Errorf("invalid characters in from address")
	}
	for _, rcpt := range msg.To {
		if hasCRLF(rcpt) {
			return fmt.Errorf("invalid characters in recipient address")
		}
	}

	body, err := buildMIME(from, msg)
	if err != nil {
		return err
	}
	addr := net.JoinHostPort(p.Host, fmt.Sprintf("%d", p.Port))
	var auth smtp.Auth
	if p.Username != "" {
		auth = smtp.PlainAuth("", p.Username, p.Password, p.Host)
	}
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	if p.Port == 465 {
		return sendTLS(dialer, addr, p.Host, auth, from, msg.To, body)
	}
	// STARTTLS on 587 (and others) is the usual Kindle path.
	conn, err := dialer.Dial("tcp", addr)
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))
	c, err := smtp.NewClient(conn, p.Host)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); ok || p.STARTTLS {
		cfg := &tls.Config{ServerName: p.Host}
		if err := c.StartTLS(cfg); err != nil {
			return err
		}
	}
	if auth != nil {
		if err := c.Auth(auth); err != nil {
			return err
		}
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	for _, rcpt := range msg.To {
		if err := c.Rcpt(rcpt); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(body); err != nil {
		return err
	}
	return w.Close()
}

func sendTLS(dialer *net.Dialer, addr, host string, auth smtp.Auth, from string, to []string, body []byte) error {
	conn, err := tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{ServerName: host})
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer c.Close()
	if auth != nil {
		if err := c.Auth(auth); err != nil {
			return err
		}
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	for _, rcpt := range to {
		if err := c.Rcpt(rcpt); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(body); err != nil {
		return err
	}
	return w.Close()
}

func buildMIME(from string, msg Message) ([]byte, error) {
	if hasCRLF(from) {
		return nil, fmt.Errorf("invalid characters in from address")
	}
	for _, rcpt := range msg.To {
		if hasCRLF(rcpt) {
			return nil, fmt.Errorf("invalid characters in recipient address")
		}
	}
	boundary := "grimmory-" + fmt.Sprintf("%d", time.Now().UnixNano())
	name := stripCRLF(msg.FileName)
	if name == "" && msg.FilePath != "" {
		name = stripCRLF(filepath.Base(msg.FilePath))
	}
	subj := stripCRLF(msg.Subject)
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\n", from)
	fmt.Fprintf(&b, "To: %s\r\n", strings.Join(msg.To, ", "))
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", empty(subj, name)))
	fmt.Fprintf(&b, "MIME-Version: 1.0\r\n")
	fmt.Fprintf(&b, "Content-Type: multipart/mixed; boundary=%s\r\n\r\n", boundary)
	fmt.Fprintf(&b, "--%s\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s\r\n", boundary, empty(msg.Body, "Sent from Grimmory."))
	if msg.FilePath != "" {
		data, err := os.ReadFile(msg.FilePath)
		if err != nil {
			return nil, err
		}
		ctype := mime.TypeByExtension(filepath.Ext(name))
		if ctype == "" {
			ctype = "application/octet-stream"
		}
		fmt.Fprintf(&b, "--%s\r\nContent-Type: %s; name=%q\r\n", boundary, ctype, name)
		fmt.Fprintf(&b, "Content-Transfer-Encoding: base64\r\n")
		fmt.Fprintf(&b, "Content-Disposition: attachment; filename=%q\r\n\r\n", name)
		enc := base64.StdEncoding.EncodeToString(data)
		for i := 0; i < len(enc); i += 76 {
			j := i + 76
			if j > len(enc) {
				j = len(enc)
			}
			b.WriteString(enc[i:j])
			b.WriteString("\r\n")
		}
		_ = io.EOF
	}
	fmt.Fprintf(&b, "--%s--\r\n", boundary)
	return []byte(b.String()), nil
}

func empty(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}
