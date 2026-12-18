package syntax

import "regexp"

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
