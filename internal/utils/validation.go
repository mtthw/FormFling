package utils

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"formfling/internal/models"
)

const (
	MaxNameCharacters    = 100
	MaxSubjectCharacters = 200
	MaxEmailBytes        = 254
)

func CleanString(input string) string {
	// Remove potentially dangerous content
	bad := []string{
		"content-type",
		"bcc:",
		"to:",
		"cc:",
		"href",
	}

	result := input
	for _, badWord := range bad {
		result = regexp.MustCompile(`(?i)`+regexp.QuoteMeta(badWord)).ReplaceAllString(result, "")
	}

	return strings.TrimSpace(result)
}

func ValidateEmail(email string) bool {
	if len(email) > MaxEmailBytes {
		return false
	}
	// RFC 5322 compliant email regex (simplified)
	emailRegex := regexp.MustCompile(`^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$`)
	return emailRegex.MatchString(email)
}

// ValidateHeaderFields bounds visitor-controlled email header values.
func ValidateHeaderFields(form models.FormData) error {
	if utf8.RuneCountInString(form.Name) > MaxNameCharacters {
		return fmt.Errorf("name must be at most %d characters", MaxNameCharacters)
	}
	if utf8.RuneCountInString(form.Subject) > MaxSubjectCharacters {
		return fmt.Errorf("subject must be at most %d characters", MaxSubjectCharacters)
	}
	return nil
}

func ValidateForm(form models.FormData) error {
	if err := ValidateHeaderFields(form); err != nil {
		return err
	}
	if strings.TrimSpace(form.Name) == "" {
		return fmt.Errorf("name is required")
	}

	if strings.TrimSpace(form.Email) == "" {
		return fmt.Errorf("email is required")
	}

	if !ValidateEmail(form.Email) {
		return fmt.Errorf("email not valid")
	}

	if utf8.RuneCountInString(strings.TrimSpace(form.Message)) < 64 {
		return fmt.Errorf("message must be at least 64 characters")
	}

	return nil
}
