package diag

import (
	"regexp"
	"strings"
)

var (
	emailPattern = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	// Domain and local account SIDs identify a person; well-known SIDs such as S-1-5-18 do not.
	accountSIDPattern = regexp.MustCompile(`S-1-5-21(-\d+){3,4}`)
)

// Redactor removes personal identifiers from diagnostic text.
type Redactor struct {
	rules []redaction
}

type redaction struct {
	pattern     *regexp.Regexp
	replacement string
}

// NewRedactor replaces the user profile path, e-mail addresses, account SIDs, the user name and the
// computer name, in that order so longer identifiers are replaced before the names they contain.
func NewRedactor(profile, user, computer string) Redactor {
	var r Redactor
	r.add(profile, "<profile>")
	r.rules = append(r.rules, redaction{emailPattern, "<email>"}, redaction{accountSIDPattern, "<sid>"})
	r.add(user, "<user>")
	r.add(computer, "<computer>")
	return r
}

func (r *Redactor) add(secret, replacement string) {
	if secret = strings.TrimSpace(secret); secret == "" {
		return
	}
	r.rules = append(r.rules, redaction{regexp.MustCompile(`(?i)` + regexp.QuoteMeta(secret)), replacement})
}

func (r Redactor) Redact(s string) string {
	for _, rule := range r.rules {
		s = rule.pattern.ReplaceAllLiteralString(s, rule.replacement)
	}
	return s
}
