package spam

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"formfling/internal/models"
)

func TestWatchRulesReloadsEveryFiveMinutes(t *testing.T) {
	dir := t.TempDir()
	rulesPath := filepath.Join(dir, "spam-rules.txt")
	queuePath := filepath.Join(dir, "spam.jsonl")
	synctest.Test(t, func(t *testing.T) {
		filter, err := NewFilter(rulesPath, queuePath)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go filter.WatchRules(ctx)
		synctest.Wait()

		checkMatch := func(subject string, want bool) {
			t.Helper()
			matched, err := filter.Quarantine(models.FormData{Subject: subject})
			if err != nil || matched != want {
				t.Fatalf("Quarantine(%q): matched = %v, err = %v; want %v, nil", subject, matched, err, want)
			}
		}
		save := func(path, contents string) {
			t.Helper()
			if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
				t.Fatal(err)
			}
		}
		poll := func() {
			time.Sleep(5 * time.Minute)
			synctest.Wait()
		}
		save(rulesPath, "xevil\n")
		time.Sleep(5*time.Minute - time.Second)
		checkMatch("xevil", false)
		time.Sleep(time.Second)
		synctest.Wait()
		checkMatch("xevil", true)

		// Editors may replace the file rather than writing to the original inode.
		info, err := os.Stat(rulesPath)
		if err != nil {
			t.Fatal(err)
		}
		replacement := filepath.Join(dir, "new-rules.txt")
		save(replacement, "offer\n")
		if err := os.Chtimes(replacement, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(replacement, rulesPath); err != nil {
			t.Fatal(err)
		}
		poll()
		checkMatch("xevil", false)
		checkMatch("offer", true)

		save(rulesPath, strings.Repeat("a", 128<<10)) // Too long for the rules parser.
		poll()
		checkMatch("offer", true)
		save(rulesPath, "# no rules\n")
		poll()
		checkMatch("offer", false)

		save(rulesPath, "offer\n")
		poll()
		checkMatch("offer", true)
		if err := os.Remove(rulesPath); err != nil {
			t.Fatal(err)
		}
		poll()
		checkMatch("offer", false)
		queue, err := os.ReadFile(queuePath)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(string(queue), "\n"); got != 4 {
			t.Fatalf("queue contains %d entries after reloads; want 4", got)
		}
	})
}
