package spam

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// Go's regexp \b only recognizes ASCII word characters.
const wordBoundary = `[^\p{L}\p{M}\p{N}_]`

type rule struct {
	phrase  string
	pattern *regexp.Regexp
}

// Rules is an ordered set of local spam phrases.
type Rules struct {
	rules []rule
}

// LoadRules reads one literal phrase per line, ignoring blank lines and lines starting with #.
// An unset path or missing file returns an empty rule set.
func LoadRules(path string) (Rules, error) {
	if path == "" {
		return Rules{}, nil
	}
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return Rules{}, nil
	}
	if err != nil {
		return Rules{}, fmt.Errorf("open spam rules: %w", err)
	}
	defer file.Close()

	var rules Rules
	scanner := bufio.NewScanner(file)
	for line := 1; scanner.Scan(); line++ {
		phrase := normalizeWhitespace(scanner.Text())
		if phrase == "" || strings.HasPrefix(phrase, "#") {
			continue
		}
		pattern, err := regexp.Compile(`(?i)(^|` + wordBoundary + `)` + regexp.QuoteMeta(phrase) + `($|` + wordBoundary + `)`)
		if err != nil {
			return Rules{}, fmt.Errorf("invalid spam rule in %q on line %d: %w", path, line, err)
		}
		rules.rules = append(rules.rules, rule{phrase: phrase, pattern: pattern})
	}
	if err := scanner.Err(); err != nil {
		return Rules{}, fmt.Errorf("read spam rules %q: %w", path, err)
	}
	return rules, nil
}

// Match returns the first matching rule in file order, or an empty string if none match.
// The subject and message are checked separately so a phrase cannot span both fields.
func (r Rules) Match(subject, message string) string {
	if len(r.rules) == 0 {
		return ""
	}
	subject = normalizeWhitespace(subject)
	message = normalizeWhitespace(message)
	for _, rule := range r.rules {
		if rule.pattern.MatchString(subject) || rule.pattern.MatchString(message) {
			return rule.phrase
		}
	}
	return ""
}

func normalizeWhitespace(text string) string {
	return strings.Join(strings.Fields(text), " ")
}
