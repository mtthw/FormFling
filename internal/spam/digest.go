package spam

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	pendingSuffix   = ".pending"
	digestHour      = 9
	digestRetry     = time.Hour
	maxPreviews     = 5
	maxPreviewRunes = 100
)

// RunDigest sends on Saturday mornings and catches up on startup. Run one worker per queue.
func (f *Filter) RunDigest(ctx context.Context, location *time.Location, send func(body string) error) {
	var accepted bool
	for ctx.Err() == nil {
		now := time.Now().In(location)
		cutoff := latestDigestTime(now)
		wakeAt := cutoff.AddDate(0, 0, 7)
		if !accepted {
			var err error
			accepted, err = f.sendDigest(cutoff, send)
			if err != nil {
				log.Printf("Spam digest not sent; will retry: %v", err)
				wakeAt = time.Now().Add(digestRetry)
			}
		}
		if accepted {
			if err := os.Remove(f.path + pendingSuffix); err != nil && !os.IsNotExist(err) {
				log.Printf("Spam digest accepted but queue cleanup failed; will retry cleanup: %v", err)
				wakeAt = time.Now().Add(digestRetry)
			} else {
				accepted = false
				// A failed batch may have taken until a later week to clear.
				continue
			}
		}
		timer := time.NewTimer(time.Until(wakeAt))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func latestDigestTime(now time.Time) time.Time {
	daysSinceSaturday := (int(now.Weekday()) - int(time.Saturday) + 7) % 7
	cutoff := time.Date(now.Year(), now.Month(), now.Day()-daysSinceSaturday, digestHour, 0, 0, 0, now.Location())
	if now.Before(cutoff) {
		cutoff = cutoff.AddDate(0, 0, -7)
	}
	return cutoff
}

func (f *Filter) sendDigest(cutoff time.Time, send func(string) error) (bool, error) {
	ready, err := f.prepareDigest(cutoff)
	if err != nil || !ready {
		return false, err
	}
	body, err := summarizeBatch(f.path + pendingSuffix)
	if err != nil {
		return false, err
	}
	if err := send(body); err != nil {
		return false, err
	}
	return true, nil
}

// Rotate a due queue under the same lock as append. New submissions then
// write to a fresh queue while SMTP sends the stable pending batch.
func (f *Filter) prepareDigest(cutoff time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	pending := f.path + pendingSuffix
	if _, err := os.Stat(pending); err == nil {
		return true, nil
	} else if !os.IsNotExist(err) {
		return false, err
	}
	first, err := firstQueuedAt(f.path)
	if err != nil || first.IsZero() || first.After(cutoff) {
		return false, err
	}
	if err := os.Rename(f.path, pending); err != nil {
		return false, err
	}
	return true, nil
}

func firstQueuedAt(path string) (time.Time, error) {
	file, err := openQueueForRead(path)
	if os.IsNotExist(err) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	defer file.Close()
	var first struct{ Timestamp time.Time }
	if err := json.NewDecoder(file).Decode(&first); err != nil {
		if errors.Is(err, io.EOF) {
			return time.Time{}, nil
		}
		return time.Time{}, err
	}
	if first.Timestamp.IsZero() {
		return time.Time{}, errors.New("first spam queue entry has no timestamp")
	}
	return first.Timestamp, nil
}

func summarizeBatch(path string) (string, error) {
	file, err := openQueueForRead(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	counts := make(map[string]int)
	var previews []string
	total := 0
	decoder := json.NewDecoder(file)
	for {
		var entry struct {
			Rule string
			Form struct{ Subject string }
		}
		if err := decoder.Decode(&entry); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return "", err
		}
		total++
		counts[entry.Rule]++
		if len(previews) < maxPreviews {
			previews = append(previews, digestPreview(entry.Form.Subject))
		}
	}
	if total == 0 {
		return "", errors.New("pending spam batch is empty")
	}
	var body strings.Builder
	fmt.Fprintf(&body, "Blocked submissions: %d\n\nBy rule:\n", total)
	rules := make([]string, 0, len(counts))
	for rule := range counts {
		rules = append(rules, rule)
	}
	sort.Strings(rules)
	for _, rule := range rules {
		fmt.Fprintf(&body, "- %s: %d\n", digestPreview(rule), counts[rule])
	}
	body.WriteString("\nSubject previews:\n")
	for _, preview := range previews {
		fmt.Fprintf(&body, "- %s\n", preview)
	}
	return body.String(), nil
}

func openQueueForRead(path string) (*os.File, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err == nil {
		err = validateQueueFile(info)
	}
	if err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

func digestPreview(text string) string {
	var words []string
	for _, word := range strings.Fields(text) {
		// Drop URL/email-like tokens, then strip punctuation and controls so
		// previews can't turn into clickable links or add lines to the digest.
		if strings.ContainsAny(strings.Trim(word, "()[]{}<>\"'.,!?"), "./:@\\") {
			words = append(words, "[redacted]")
			continue
		}
		plain := strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsNumber(r) {
				return r
			}
			return -1
		}, word)
		if plain != "" {
			words = append(words, plain)
		}
	}
	preview := []rune(strings.Join(words, " "))
	if len(preview) > maxPreviewRunes {
		return string(preview[:maxPreviewRunes]) + "…"
	}
	if len(preview) == 0 {
		return "[none]"
	}
	return string(preview)
}
