package storeypole

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

type sort uint8

const (
	boolean sort = iota + 1
	integer
	failure
)

type term struct {
	code string
	sort sort
	nil  bool // A literal nil, so interface equality cannot compare error identities.
}

func app(operator string, args ...string) string {
	return "(" + operator + " " + strings.Join(args, " ") + ")"
}

func conjunction(args ...string) string { return junction("and", "true", args) }
func disjunction(args ...string) string { return junction("or", "false", args) }

func junction(op, identity string, args []string) string {
	switch len(args) {
	case 0:
		return identity
	case 1:
		return args[0]
	default:
		return app(op, args...)
	}
}

func integerCode(s string) string {
	if magnitude, negative := strings.CutPrefix(s, "-"); negative {
		return app("-", magnitude)
	}
	return s
}

var exprToken = regexp.MustCompile(`^[\t ]*([a-zA-Z_][a-zA-Z0-9_]*|[0-9]+|<=|>=|==|!=|[()*+<>-])`)

type expression struct {
	rest  string
	token string
	names map[string]term
	err   error
}

func predicate(text string, names map[string]term) (string, error) {
	p := expression{rest: text, names: names}
	p.advance()
	value := p.parse(1)
	if p.err != nil {
		return "", p.err
	}
	if p.token != "" {
		return "", fmt.Errorf("unexpected token %q", p.token)
	}
	if value.sort != boolean {
		return "", fmt.Errorf("expected a Boolean predicate")
	}
	return value.code, nil
}

func (p *expression) advance() {
	p.rest = strings.TrimSpace(p.rest)
	p.token = ""
	if p.rest == "" || p.err != nil {
		return
	}
	match := exprToken.FindStringSubmatch(p.rest)
	if match == nil {
		p.err = fmt.Errorf("unsupported expression syntax at %q", p.rest)
		return
	}
	p.token, p.rest = match[1], p.rest[len(match[0]):]
}

func precedence(op string) int {
	switch op {
	case "implies":
		return 1
	case "or":
		return 2
	case "and":
		return 3
	case "==", "!=":
		return 4
	case "<", "<=", ">", ">=":
		return 5
	case "+", "-":
		return 6
	case "*":
		return 7
	default:
		return 0
	}
}

func (p *expression) parse(minimum int) term {
	left := p.primary()
	for p.err == nil && precedence(p.token) >= minimum {
		op := p.token
		prec := precedence(op)
		p.advance()
		next := prec + 1
		if op == "implies" {
			next = prec
		}
		right := p.parse(next)
		left = p.binary(op, left, right)
		if prec == 5 {
			left = p.chain(left, right)
		}
		if prec == 4 && precedence(p.token) == 4 {
			p.err = fmt.Errorf("equality comparisons cannot be chained")
		}
	}
	return left
}

func (p *expression) chain(test, previous term) term {
	for p.err == nil && precedence(p.token) == 5 {
		op := p.token
		p.advance()
		next := p.parse(6)
		comparison := p.binary(op, previous, next)
		test = p.binary("and", test, comparison)
		previous = next
	}
	return test
}

func (p *expression) primary() term {
	word := p.token
	p.advance()
	switch word {
	case "(":
		value := p.parse(1)
		if p.token != ")" && p.err == nil {
			p.err = fmt.Errorf("missing closing parenthesis")
		}
		p.advance()
		return value
	case "not", "-":
		value := p.primary()
		expected := boolean
		if word == "-" {
			expected = integer
		}
		if value.sort == expected {
			return term{code: app(word, value.code), sort: expected}
		}
	case "true", "false":
		return term{code: word, sort: boolean}
	case "nil":
		return term{code: "false", sort: failure, nil: true}
	default:
		if bound, ok := p.names[word]; ok {
			return bound
		}
		if number, ok := new(big.Int).SetString(word, 10); ok {
			return term{code: integerCode(number.String()), sort: integer}
		}
	}
	if p.err == nil {
		p.err = fmt.Errorf("unknown name or invalid operand %q", word)
	}
	return term{}
}

func (p *expression) binary(op string, left, right term) term {
	value, err := binaryTerm(op, left, right)
	if p.err == nil {
		p.err = err
	}
	return value
}

func binaryTerm(op string, left, right term) (term, error) {
	if op == "==" || op == "!=" {
		if left.sort != right.sort || (left.sort == failure && !left.nil && !right.nil) {
			return term{}, fmt.Errorf("%s requires compatible values or an error compared with nil", op)
		}
		return term{code: app(logicOperator[op], left.code, right.code), sort: boolean}, nil
	}
	input, output := integer, integer
	if precedence(op) <= 3 {
		input, output = boolean, boolean
	} else if precedence(op) == 5 {
		output = boolean
	}
	if left.sort != input || right.sort != input {
		return term{}, fmt.Errorf("invalid operands for %s", op)
	}
	if mapped := logicOperator[op]; mapped != "" {
		op = mapped
	}
	return term{code: app(op, left.code, right.code), sort: output}, nil
}

var logicOperator = map[string]string{"==": "=", "!=": "distinct", "implies": "=>"}
