package services

import (
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"testing"

	"formfling/internal/config"
	"formfling/internal/models"
	"formfling/internal/utils"
)

func TestBuildMessagePlainTextAndReplyTo(t *testing.T) {
	service := NewEmailService(&config.Config{
		FromEmail: "contact@mtthw.xyz",
		ToEmail:   "owner@example.com",
		ToName:    "Owner",
		Timezone:  "UTC",
	})
	form := models.FormData{
		Name:    "Éva Smith\r\nBcc: somebody@example.com",
		Email:   "eva@example.com",
		Subject: "Project enquiry\r\nBcc: somebody@example.com",
		Message: "Hello,\nHere is my café idea.",
		Phone:   "+353 1234567",
	}
	raw, err := service.buildMessage(form, "https://example.com/contact")
	if err != nil {
		t.Fatal(err)
	}
	message, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	from, err := mail.ParseAddress(message.Header.Get("From"))
	if err != nil || from.Address != "contact@mtthw.xyz" || from.Name != "Éva Smith Bcc: somebody@example.com" {
		t.Fatalf("unexpected From: %q (%v)", message.Header.Get("From"), err)
	}
	replyTo, err := mail.ParseAddress(message.Header.Get("Reply-To"))
	if err != nil || replyTo.Address != "eva@example.com" {
		t.Errorf("unexpected Reply-To: %q (%v)", message.Header.Get("Reply-To"), err)
	}
	if message.Header.Get("Bcc") != "" {
		t.Error("form values injected a Bcc header")
	}
	if message.Header.Get("Date") == "" {
		t.Error("missing Date header")
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(message.Header.Get("Subject"))
	if err != nil || subject != "Project enquiry Bcc: somebody@example.com" {
		t.Errorf("unexpected Subject: %q (%v)", subject, err)
	}
	if got := message.Header.Get("Content-Type"); got != "text/plain; charset=UTF-8" {
		t.Errorf("unexpected Content-Type: %q", got)
	}
	decoded, err := io.ReadAll(quotedprintable.NewReader(message.Body))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Hello,\r\nHere is my café idea.", "From: Éva Smith", "Phone: +353 1234567", "Submitted from: https://example.com/contact"} {
		if !strings.Contains(string(decoded), want) {
			t.Errorf("body does not contain %q: %q", want, decoded)
		}
	}
}

func TestBuildMessageRejectsInvalidReplyTo(t *testing.T) {
	service := NewEmailService(&config.Config{
		FromEmail: "contact@mtthw.xyz",
		ToEmail:   "owner@example.com",
		Timezone:  "UTC",
	})
	_, err := service.buildMessage(models.FormData{Email: "alice@example.com\r\nBcc: target@example.com"}, "")
	if err == nil {
		t.Fatal("expected invalid reply address to be rejected")
	}
}

func TestBuildMessageFallbackSubjectAndOptionalFields(t *testing.T) {
	service := NewEmailService(&config.Config{
		FromEmail: "contact@mtthw.xyz",
		ToEmail:   "owner@example.com",
		Timezone:  "UTC",
	})
	raw, err := service.buildMessage(models.FormData{
		Name: "Alice", Email: "alice@example.com", Message: "Hello",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	message, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got := message.Header.Get("Content-Type"); got != "text/plain; charset=UTF-8" {
		t.Errorf("unexpected Content-Type: %q", got)
	}
	if got := message.Header.Get("Subject"); got != "Message from Alice" {
		t.Errorf("unexpected fallback subject: %q", got)
	}
	decoded, err := io.ReadAll(quotedprintable.NewReader(message.Body))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(decoded), "Phone:") || strings.Contains(string(decoded), "Website:") || strings.Contains(string(decoded), "Submitted from:") {
		t.Error("empty optional fields appeared in body")
	}
}

func TestBuildMessageFoldsHeadersWithoutChangingValues(t *testing.T) {
	for _, text := range []string{"A", "é", "🙂", "a \"\\ b "} {
		for _, fallback := range []bool{false, true} {
			t.Run(fmt.Sprintf("%q/fallback=%t", text, fallback), func(t *testing.T) {
				name := strings.TrimSpace(strings.Repeat(text, 10))
				if text != "a \"\\ b " {
					name = strings.Repeat(text, utils.MaxNameCharacters)
				}
				subject := strings.TrimSpace(strings.Repeat(text, 20))
				if text != "a \"\\ b " {
					subject = strings.Repeat(text, utils.MaxSubjectCharacters)
				}
				if fallback {
					subject = ""
				}
				// Configured recipient names must also be safely folded.
				toName := strings.TrimSpace(strings.Repeat(text, 1200))
				service := NewEmailService(&config.Config{
					FromEmail: "sender@example.com", ToEmail: "owner@example.com",
					ToName: toName, Timezone: "UTC",
				})
				raw, err := service.buildMessage(models.FormData{
					Name: name, Email: "alice@example.com", Subject: subject,
				}, "")
				if err != nil {
					t.Fatal(err)
				}
				headers := strings.SplitN(raw, "\r\n\r\n", 2)[0]
				for _, line := range strings.Split(headers, "\r\n") {
					if len(line) > 78 {
						t.Errorf("header line exceeds 78 bytes: %d", len(line))
					}
				}
				message, err := mail.ReadMessage(strings.NewReader(raw))
				if err != nil {
					t.Fatal(err)
				}
				for header, want := range map[string]string{"From": name, "To": toName} {
					addr, err := mail.ParseAddress(message.Header.Get(header))
					if err != nil || addr.Name != want {
						t.Fatalf("%s did not round-trip: %v", header, err)
					}
				}
				want := subject
				if fallback {
					want = "Message from " + name
				}
				got, err := new(mime.WordDecoder).DecodeHeader(message.Header.Get("Subject"))
				if err != nil || got != want {
					t.Fatalf("subject did not round-trip: %q, %v", got, err)
				}
			})
		}
	}
}

func TestBuildMessageRejectsOversizedHeaderFields(t *testing.T) {
	service := NewEmailService(&config.Config{
		FromEmail: "sender@example.com", ToEmail: "owner@example.com", Timezone: "UTC",
	})
	for _, form := range []models.FormData{
		{Name: strings.Repeat("a", 101), Email: "alice@example.com"},
		{Name: "Alice", Email: "alice@example.com", Subject: strings.Repeat("a", 1200)},
		{Name: "Alice", Email: strings.Repeat("a", 243) + "@example.com"},
	} {
		if _, err := service.buildMessage(form, ""); err == nil {
			t.Fatal("expected oversized header field to be rejected")
		}
	}
}
