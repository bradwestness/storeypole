package syntax

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	separatorPattern = regexp.MustCompile(`^:?-{3,}:?$`)
	clausePattern    = regexp.MustCompile("^- (Given|Returns) `([^`]+)`$")
	whenPattern      = regexp.MustCompile("^- When `([^`]+)`, returns `([^`]+)`$")
	paramPattern     = regexp.MustCompile("^- Param `([A-Za-z_][A-Za-z0-9_]*)`: .+$")
	constantPattern  = regexp.MustCompile("^- `([A-Za-z_][A-Za-z0-9_]*) = ([^`]+)`$")
)

func MatchClause(text string) []string   { return clausePattern.FindStringSubmatch(text) }
func MatchWhen(text string) []string     { return whenPattern.FindStringSubmatch(text) }
func MatchParamDoc(text string) []string { return paramPattern.FindStringSubmatch(text) }
func MatchConstant(text string) []string { return constantPattern.FindStringSubmatch(text) }
func IsTableSeparator(text string) bool  { return separatorPattern.MatchString(text) }
func IsIdentifier(text string) bool      { return coreIdentifier.MatchString(text) }

// ParseUnchecked recognizes a Core v0.5 `- Unchecked: `<reason>“ directive.
func ParseUnchecked(line string) (string, bool, error) {
	body, ok := strings.CutPrefix(strings.TrimSpace(line), "- ")
	if !ok {
		return "", false, nil
	}
	body = strings.TrimSpace(body)
	rest, ok := strings.CutPrefix(body, "Unchecked")
	if !ok || (rest != "" && rest[0] != ':' && rest[0] != ' ' && rest[0] != '\t') {
		return "", false, nil
	}
	rest = strings.TrimSpace(rest)
	val, hasColon := strings.CutPrefix(rest, ":")
	if !hasColon {
		return "", true, fmt.Errorf("malformed '- Unchecked' directive; expected '- Unchecked: `<reason>`'")
	}
	reason, valid := Code(val)
	if !valid || strings.TrimSpace(reason) == "" {
		return "", true, fmt.Errorf("'- Unchecked:' requires a non-empty backtick-delimited reason")
	}
	return strings.TrimSpace(reason), true, nil
}
