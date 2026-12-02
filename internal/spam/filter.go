package spam

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"formfling/internal/models"
)

const maxQueueBytes = 32 << 20 // Bound disk use even if the public form is flooded.

// Filter saves submissions matching local spam rules to a private JSONL queue.
// Only one FormFling process should write to a given queue file.
type Filter struct {
	rules     atomic.Pointer[Rules]
	rulesPath string
	rulesInfo os.FileInfo // Set at startup and then owned by the polling goroutine.
	path      string
	mu        sync.Mutex
}

type queueEntry struct {
	Timestamp time.Time       `json:"timestamp"`
	Rule      string          `json:"rule"`
	Form      models.FormData `json:"form"`
}

// NewFilter returns nil when no rules path is configured. A configured path
// can be watched even if the file is initially missing or empty.
func NewFilter(rulesPath, queuePath string) (*Filter, error) {
	if rulesPath == "" {
		return nil, nil
	}
	f := &Filter{rulesPath: rulesPath, path: queuePath}
	if err := f.reloadRules(); err != nil {
		return nil, err
	}
	return f, nil
}

// Quarantine reports whether a submission matched. A match is never sent as
// email, even if the queue write fails.
func (f *Filter) Quarantine(form models.FormData) (bool, error) {
	rules := f.rules.Load()
	if rules == nil {
		return false, nil
	}
	matched := rules.Match(form.Subject, form.Message)
	if matched == "" {
		return false, nil
	}
	entry, err := json.Marshal(queueEntry{Timestamp: time.Now().UTC(), Rule: matched, Form: form})
	if err != nil {
		return true, err
	}
	return true, f.writeEntry(append(entry, '\n'))
}

func (f *Filter) writeEntry(entry []byte) (err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	defer func() {
		if err != nil {
			err = fmt.Errorf("spam queue %q: %w", f.path, err)
		}
	}()
	file, err := os.OpenFile(f.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if err := validateQueueFile(info); err != nil {
		return err
	}
	if len(entry) == 0 {
		return nil
	}
	pending, err := os.Stat(f.path + pendingSuffix)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	size := info.Size()
	if pending != nil {
		size += pending.Size()
	}
	if size+int64(len(entry)) > maxQueueBytes {
		return errors.New("queue is full")
	}
	if n, err := file.Write(entry); err != nil {
		if n > 0 {
			return errors.Join(err, file.Truncate(info.Size()))
		}
		return err
	}
	return file.Sync()
}

func validateQueueFile(info os.FileInfo) error {
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return errors.New("must be a regular file accessible only by its owner")
	}
	return nil
}
