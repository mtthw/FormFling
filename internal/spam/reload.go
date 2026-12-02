package spam

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"
)

const rulesPollInterval = 5 * time.Minute

// WatchRules checks for changes until ctx is canceled. Run one watcher per filter.
func (f *Filter) WatchRules(ctx context.Context) {
	ticker := time.NewTicker(rulesPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := f.reloadRules(); err != nil {
				log.Printf("Could not reload spam rules; keeping previous rules: %v", err)
			}
		}
	}
}

func (f *Filter) reloadRules() error {
	info, err := statRulesFile(f.rulesPath)
	if err != nil {
		return err
	}
	if sameRulesFile(f.rulesInfo, info) {
		return nil
	}
	if info == nil {
		f.rules.Store(nil)
		f.rulesInfo = nil
		return nil
	}

	rules, err := LoadRules(f.rulesPath)
	if err != nil {
		return err
	}
	// An editor may save or replace the file while we're reading it.
	after, err := statRulesFile(f.rulesPath)
	if err != nil {
		return err
	}
	if !sameRulesFile(info, after) {
		return fmt.Errorf("%q changed during reload", f.rulesPath)
	}
	if len(rules.rules) == 0 {
		f.rules.Store(nil)
	} else {
		if f.rules.Load() == nil {
			if err := f.writeEntry(nil); err != nil {
				return err
			}
		}
		f.rules.Store(&rules)
	}
	f.rulesInfo = info
	return nil
}

func statRulesFile(path string) (os.FileInfo, error) {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("spam rules %q must be a regular file", path)
	}
	return info, nil
}

func sameRulesFile(a, b os.FileInfo) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return os.SameFile(a, b) && a.Size() == b.Size() && a.Mode() == b.Mode() && a.ModTime().Equal(b.ModTime())
}
