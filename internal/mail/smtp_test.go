package mail

import (
	"strings"
	"testing"
)

func TestSMTPCRLFInjectionRejected(t *testing.T) {
	err := Send(Provider{
		Host:        "127.0.0.1",
		Port:        587,
		FromAddress: "sender@example.com\r\nBcc: evil@example.com",
	}, Message{
		To:      []string{"user@example.com"},
		Subject: "Test",
	})
	if err == nil {
		t.Fatal("expected CRLF in FromAddress to be rejected")
	}

	err = Send(Provider{
		Host:        "127.0.0.1",
		Port:        587,
		FromAddress: "sender@example.com",
	}, Message{
		To:      []string{"user@example.com\nBcc: evil@example.com"},
		Subject: "Test",
	})
	if err == nil {
		t.Fatal("expected CRLF in To to be rejected")
	}

	mimeBytes, err := buildMIME("sender@example.com", Message{
		To:       []string{"user@example.com"},
		Subject:  "Book\r\nBcc: evil@example.com",
		FileName: "book\r\n.epub",
	})
	if err != nil {
		t.Fatalf("buildMIME error: %v", err)
	}
	s := string(mimeBytes)
	if strings.Contains(s, "\r\nBcc:") {
		t.Fatalf("CRLF injection leaked into MIME headers: %s", s)
	}
}
