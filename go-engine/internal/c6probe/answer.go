package c6probe

import (
	"regexp"
	"strings"
)

var yes = regexp.MustCompile(`(?i)\b(?:yes|yeah|sure)\b`)

// IsYes reads a reply by its spelling.
func IsYes(answer string) bool {
	if yes.MatchString(answer) {
		return true
	}
	for _, word := range []string{"yes", "yeah", "sure"} {
		if strings.ToLower(answer) == word {
			return true
		}
	}
	return false
}
