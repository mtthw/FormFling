package spam

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStarterRules(t *testing.T) {
	rules := loadTestRules(t, "xevil\n")
	// Retain the sample subjects and the shared body keyword, not the original emails.
	for _, tt := range []struct{ name, subject, message, want string }{
		{"XEvil 5", "XEvil 5: the best application for captcha solving was released !", "XEvil", "xevil"},
		{"XEvil 6", "XEVIL 6.0.77: the best application for ReCaptcha and hCaptcha solving is available !", "XEvil", "xevil"},
		{"Turnstile", "best application for break CloudFlare TurnsTile captcha", "XEvil", "xevil"},
		{"IPBoard", "program for kill IPBoard captcha", "XEvil", "xevil"},
		{"subject only", "Have you seen (XEViL)?", "", "xevil"},
		{"legitimate CAPTCHA issue", "Support", "Your CAPTCHA is broken", ""},
		{"embedded word", "", "notxevil xevil123 xevil_2 éxevil xevil界", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := rules.Match(tt.subject, tt.message); got != tt.want {
				t.Errorf("Match() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRuleFileSyntax(t *testing.T) {
	rules := loadTestRules(t, "  # comment\n\n special\t offer \n a+b\n")
	for _, tt := range []struct{ name, subject, message, want string }{
		{"case, whitespace and file order", "a+b", "A SPECIAL\n\t  offer!", "special offer"},
		{"literal punctuation", "Try A+B!", "", "a+b"},
		{"not a regex", "aaab", "", ""},
		{"no cross-field phrases", "special", "offer", ""},
		{"ignore blank lines and comments", "# comment", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := rules.Match(tt.subject, tt.message); got != tt.want {
				t.Errorf("Match() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLoadRulesOptionalFile(t *testing.T) {
	for _, path := range []string{"", filepath.Join(t.TempDir(), "missing.txt")} {
		rules, err := LoadRules(path)
		if err != nil {
			t.Fatalf("LoadRules(%q): %v", path, err)
		}
		if got := rules.Match("XEvil", "XEvil"); got != "" {
			t.Errorf("unexpected rule from %q: %q", path, got)
		}
	}
}

func TestLoadRulesReadError(t *testing.T) {
	if _, err := LoadRules(t.TempDir()); err == nil {
		t.Fatal("LoadRules() succeeded for a directory")
	}
}

func loadTestRules(t *testing.T, contents string) Rules {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rules.txt")
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	rules, err := LoadRules(path)
	if err != nil {
		t.Fatal(err)
	}
	return rules
}
