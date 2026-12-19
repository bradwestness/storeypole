package syntax

import (
	"regexp"
	"strings"
	"time"
)

const coreQuoted = `(?:b?"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')`

var (
	hostStore    = regexp.MustCompile(`^(db|fs)\[\s*(` + coreQuoted + `)\s*\]\s*(.*)$`)
	hostHTTP     = regexp.MustCompile(`^http\s+([A-Z]+)\s+(` + coreQuoted + `)\s+(.+)$`)
	httpResponse = regexp.MustCompile(`^->\s*([0-9]{3})\s+(` + coreQuoted + `)$`)
	hostNet      = regexp.MustCompile(`^net\s+(tcp)\s+(` + coreQuoted + `)\s+(.+)$`)
	netResponse  = regexp.MustCompile(`^->\s*(` + coreQuoted + `)$`)
	advanceClock = regexp.MustCompile(`^advance_clock\(\s*[0-9]+(?:\.[0-9]+)?(?:ms|s|m|h)\s*\)$`)
	quotedValue  = regexp.MustCompile(`^` + coreQuoted + `$`)
)

func validScenarioStep(kind, expr string) bool {
	if kind == "When" {
		if strings.HasPrefix(expr, "advance_clock(") {
			return advanceClock.MatchString(expr)
		}
		call, err := ParseExpr(expr)
		return err == nil && call.Op == "call"
	}
	if fields := hostStore.FindStringSubmatch(expr); fields != nil {
		op := "=="
		if kind == "Given" {
			op = "="
		}
		value, assigned := strings.CutPrefix(fields[3], op)
		return scenarioBytes(fields[2]) && (fields[3] == "is absent" || (assigned && scenarioBytes(value)))
	}
	if fields := hostHTTP.FindStringSubmatch(expr); fields != nil {
		return scenarioBytes(fields[2]) && validHTTPDirective(kind, fields[3])
	}
	if fields := hostNet.FindStringSubmatch(expr); fields != nil {
		return scenarioBytes(fields[2]) && validNetDirective(kind, fields[3])
	}
	if kind == "Given" {
		return validScenarioSetup(expr)
	}
	return validScenarioAssertion(expr)
}

func scenarioBytes(text string) bool {
	text = strings.TrimSpace(text)
	return quotedValue.MatchString(text) && validCoreString(strings.TrimPrefix(text, "b"))
}

func validHTTPDirective(kind, directive string) bool {
	if kind == "Given" {
		if directive == "-> timeout" {
			return true
		}
		match := httpResponse.FindStringSubmatch(directive)
		return match != nil && match[1][0] != '0' && scenarioBytes(match[2])
	}
	if directive == "was called" || directive == "was not called" {
		return true
	}
	value, ok := strings.CutPrefix(directive, "was called with ")
	return ok && scenarioBytes(value)
}

func validNetDirective(kind, directive string) bool {
	if kind == "Given" {
		if directive == "-> timeout" {
			return true
		}
		match := netResponse.FindStringSubmatch(directive)
		return match != nil && scenarioBytes(match[1])
	}
	if directive == "was called" || directive == "was not called" {
		return true
	}
	value, ok := strings.CutPrefix(directive, "was called with ")
	return ok && scenarioBytes(value)
}

func validScenarioSetup(expr string) bool {
	name, value, ok := strings.Cut(expr, "=")
	if !ok {
		return false
	}
	value = strings.TrimSpace(value)
	switch strings.TrimSpace(name) {
	case "seed":
		_, err := ParseSigned(value, 64)
		return err == nil
	case "clock":
		text, ok := DecodeString(value)
		if !ok {
			return false
		}
		timestamp, err := time.Parse(time.RFC3339Nano, text)
		_, offset := timestamp.Zone()
		return err == nil && offset == 0
	}
	return false
}

func validScenarioAssertion(expr string) bool {
	target, remainder, ok := strings.Cut(expr, " ")
	if !ok || (target != "returns" && target != "stdout") {
		return false
	}
	operator, value, ok := strings.Cut(strings.TrimSpace(remainder), " ")
	if !ok {
		return false
	}
	if operator == "contains" || (target == "stdout" && operator == "==") {
		return scenarioBytes(value)
	}
	_, err := ParseExpr(value)
	return operator == "==" && err == nil
}

func validFuzzGenerator(value string) bool {
	kind, args, ok := strings.Cut(value, "(")
	args, ends := strings.CutSuffix(args, ")")
	if !ok || !ends {
		return false
	}
	kind = strings.TrimSpace(kind)
	ranges := CommaList(args)
	switch kind {
	case "int", "bytes", "ascii":
		return len(ranges) == 1 && validFuzzRange(ranges[0], kind != "int")
	case "buf":
		return len(ranges) == 2 && validFuzzRange(ranges[0], true) && validFuzzRange(ranges[1], false)
	}
	return false
}

func validFuzzRange(value string, nonNegative bool) bool {
	left, right, ok := strings.Cut(value, "..=")
	if !ok {
		return false
	}
	left, right = strings.TrimSpace(left), strings.TrimSpace(right)
	low, lowErr := ParseSigned(left, 64)
	high, highErr := ParseSigned(right, 64)
	// Bounds can name module constants. Their value and type are checked
	// when a verifier resolves the generator.
	if (lowErr != nil && !coreIdentifier.MatchString(left)) || (highErr != nil && !coreIdentifier.MatchString(right)) {
		return false
	}
	if nonNegative && ((lowErr == nil && low < 0) || (highErr == nil && high < 0)) {
		return false
	}
	return lowErr != nil || highErr != nil || low <= high
}

func scenarioStep(line Line) (string, string, error) {
	bullet, ok := strings.CutPrefix(line.Text, "- ")
	kind, rest, separated := strings.Cut(bullet, " ")
	value, code := Code(rest)
	if !ok || !separated || !code || (kind != "Given" && kind != "When" && kind != "Then") {
		return "", "", line.Errorf("expected a Core Given, When, or Then scenario step")
	}
	value = strings.TrimSpace(value)
	if !validScenarioStep(kind, value) {
		return "", "", line.Errorf("malformed scenario %s clause %q", kind, value)
	}
	return kind, value, nil
}

// MatchStore returns the store, quoted key, and directive of a host clause.
func MatchStore(expr string) []string { return hostStore.FindStringSubmatch(expr) }

// MatchHTTP returns the method, quoted URL, and directive of an HTTP clause.
func MatchHTTP(expr string) []string { return hostHTTP.FindStringSubmatch(expr) }

// MatchHTTPResponse returns the status and quoted body in a scripted response.
func MatchHTTPResponse(expr string) []string { return httpResponse.FindStringSubmatch(expr) }

// MatchNet returns the network, quoted address, and directive of a net clause.
func MatchNet(expr string) []string { return hostNet.FindStringSubmatch(expr) }

// MatchNetResponse returns the quoted payload in a scripted net response.
func MatchNetResponse(expr string) []string { return netResponse.FindStringSubmatch(expr) }

func IsClockAdvance(expr string) bool { return advanceClock.MatchString(expr) }

func IsScenarioBytes(expr string) bool { return scenarioBytes(expr) }
