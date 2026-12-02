package spam

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"formfling/internal/models"
)

func TestFilterQueueSurvivesReopening(t *testing.T) {
	dir := t.TempDir()
	rulesPath := filepath.Join(dir, "spam-rules.txt")
	queuePath := filepath.Join(dir, "spam.jsonl")
	if err := os.WriteFile(rulesPath, []byte("xevil\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		filter, err := NewFilter(rulesPath, queuePath)
		if err != nil {
			t.Fatal(err)
		}
		if matched, err := filter.Quarantine(models.FormData{Subject: "XEvil"}); !matched || err != nil {
			t.Fatalf("Quarantine: matched = %v, err = %v", matched, err)
		}
	}
	queue, err := os.ReadFile(queuePath)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(string(queue), "\n"); lines != 2 {
		t.Errorf("got %d entries after reopening, want 2", lines)
	}
	info, err := os.Stat(queuePath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("queue permissions = %o, want 600", info.Mode().Perm())
	}
}

func TestFilterWithoutRulesDoesNotCreateQueue(t *testing.T) {
	dir := t.TempDir()
	queuePath := filepath.Join(dir, "spam.jsonl")
	filter, err := NewFilter(filepath.Join(dir, "missing.txt"), queuePath)
	if filter == nil || err != nil {
		t.Fatalf("NewFilter: got filter = %v, err = %v; want watchable filter and no error", filter, err)
	}
	if matched, err := filter.Quarantine(models.FormData{Subject: "XEvil"}); matched || err != nil {
		t.Fatalf("Quarantine without rules: matched = %v, err = %v", matched, err)
	}
	if _, err := os.Stat(queuePath); !os.IsNotExist(err) {
		t.Fatalf("expected no queue, got %v", err)
	}
}

func TestFilterDoesNotAppendPastQueueLimit(t *testing.T) {
	dir := t.TempDir()
	rulesPath := filepath.Join(dir, "spam-rules.txt")
	queuePath := filepath.Join(dir, "spam.jsonl")
	if err := os.WriteFile(rulesPath, []byte("xevil\n"), 0600); err != nil {
		t.Fatal(err)
	}
	filter, err := NewFilter(rulesPath, queuePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(queuePath, maxQueueBytes); err != nil {
		t.Fatal(err)
	}
	if matched, err := filter.Quarantine(models.FormData{Subject: "XEvil"}); !matched || err == nil {
		t.Fatalf("Quarantine on full queue: matched = %v, err = %v", matched, err)
	}
	info, err := os.Stat(queuePath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != maxQueueBytes {
		t.Errorf("queue size = %d, want %d", info.Size(), maxQueueBytes)
	}
}
