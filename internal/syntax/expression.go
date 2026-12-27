package syntax

import (
	"fmt"
	"regexp"
	"strings"
)

type Expr struct {
	Op   string
	Text string
	Args []*Expr
}

type expressionParser struct {
	remaining string
	token     string
	err       error
	depth     int
}

var coreExpressionToken = regexp.MustCompile(`^(?:b?"(?:[^"\\\r\n]|\\[^\r\n])*"|'(?:[^'\\\r\n]|\\[^\r\n])*'|[A-Za-z_][A-Za-z0-9_]*|0[xX][0-9a-fA-F]+(?:_[0-9a-fA-F]+)*|[0-9]+(?:_[0-9]+)*(?:\.[0-9]+(?:_[0-9]+)*)?(?:[eE][+-]?[0-9]+)?|::|<<|>>|<=|>=|==|!=|\\\||[()[\]{},.:+*/%&^|<>-])`)

var corePrecedence = map[string]int{
	"implies": 1, "or": 2, "and": 3, "==": 4, "!=": 4,
	"<": 5, "<=": 5, ">": 5, ">=": 5, "is": 5, "between": 5,
	"|": 6, "^": 7, "&": 8, "<<": 9, ">>": 9, "+": 10, "-": 10,
	"*": 11, "/": 11, "%": 11,
}

func ParseExpr(source string) (*Expr, error) {
	p := expressionParser{remaining: source}
	p.advance()
	expr := p.parse(1)
	if p.err == nil && p.token != "" {
		p.fail("unexpected token %q", p.token)
	}
	return expr, p.err
}

func (p *expressionParser) fail(message string, args ...any) {
	if p.err == nil {
		p.err = fmt.Errorf(message, args...)
	}
}

func (p *expressionParser) advance() {
	p.remaining = strings.TrimSpace(p.remaining)
	p.token = ""
	if p.remaining == "" || p.err != nil {
		return
	}
	word := coreExpressionToken.FindString(p.remaining)
	if word == "" {
		p.fail("invalid expression syntax at %q", p.remaining)
		return
	}
	p.remaining = p.remaining[len(word):]
	p.token = strings.TrimPrefix(word, "\\")
}

func (p *expressionParser) accept(token string) bool {
	if p.token != token || p.err != nil {
		return false
	}
	p.advance()
	return true
}

func (p *expressionParser) require(token string) {
	if !p.accept(token) {
		p.fail("expected %q, got %q", token, p.token)
	}
}

func (p *expressionParser) parse(minimum int) *Expr {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > 256 {
		p.fail("expression nesting limit exceeded")
		return &Expr{}
	}
	left := p.operand()
	for p.err == nil && corePrecedence[p.token] >= minimum {
		op := p.token
		p.advance()
		left = p.infix(op, left)
	}
	return left
}

func (p *expressionParser) infix(op string, left *Expr) *Expr {
	prec := corePrecedence[op]
	switch op {
	case "implies":
		return &Expr{Op: op, Args: []*Expr{left, p.parse(prec)}}
	case "between":
		low := p.parse(prec + 1)
		p.require("and")
		return &Expr{Op: op, Args: []*Expr{left, low, p.parse(prec + 1)}}
	case "is":
		if p.accept("not") {
			op = "is not"
		}
		return &Expr{Op: op, Text: p.identifier(), Args: []*Expr{left}}
	}
	right := p.parse(prec + 1)
	expr := &Expr{Op: op, Args: []*Expr{left, right}}
	if IsOrdering(op) && IsOrdering(p.token) {
		return p.chain(expr, right)
	}
	if prec == corePrecedence["=="] && corePrecedence[p.token] == prec {
		p.fail("equality comparisons cannot be chained")
	}
	return expr
}

func IsOrdering(op string) bool {
	return op == "<" || op == "<=" || op == ">" || op == ">="
}

func (p *expressionParser) chain(first, previous *Expr) *Expr {
	tests := []*Expr{first}
	for p.err == nil && IsOrdering(p.token) {
		op := p.token
		p.advance()
		next := p.parse(corePrecedence[op] + 1)
		tests = append(tests, &Expr{Op: op, Args: []*Expr{previous, next}})
		previous = next
	}
	return &Expr{Op: "chain", Args: tests}
}

func (p *expressionParser) operand() *Expr {
	if p.token == "-" || p.token == "not" {
		op := p.token
		p.advance()
		return &Expr{Op: op, Args: []*Expr{p.parse(12)}}
	}
	value := p.primary()
	for p.err == nil && p.accept(".") {
		value = &Expr{Op: "member", Text: p.identifier(), Args: []*Expr{value}}
	}
	return value
}

func (p *expressionParser) primary() *Expr {
	switch token := p.token; token {
	case "(":
		p.advance()
		value := p.parse(1)
		p.require(")")
		return value
	case "if":
		p.advance()
		condition := p.parse(1)
		p.require("then")
		yes := p.parse(1)
		p.require("else")
		return &Expr{Op: "if", Args: []*Expr{condition, yes, p.parse(1)}}
	case "{":
		p.advance()
		return &Expr{Op: "record", Args: p.arguments("}", true)}
	case "[":
		p.advance()
		return &Expr{Op: "list", Args: p.arguments("]", false)}
	default:
		return p.atom()
	}
}

func (p *expressionParser) atom() *Expr {
	word := p.token
	switch {
	case word == "":
		p.fail("expected an expression operand")
	case word[0] == '"' || word[0] == '\'' || strings.HasPrefix(word, "b\""):
		p.advance()
		if !validCoreString(strings.TrimPrefix(word, "b")) {
			p.fail("invalid escape in string literal %q", word)
		}
		return &Expr{Op: "literal", Text: word}
	case word[0] >= '0' && word[0] <= '9':
		p.advance()
		return &Expr{Op: "literal", Text: word}
	default:
		name := p.identifier()
		for p.accept("::") {
			name += "::" + p.identifier()
		}
		if p.accept("(") {
			return &Expr{Op: "call", Text: name, Args: p.arguments(")", false)}
		}
		if p.accept("{") {
			return &Expr{Op: "record", Text: name, Args: p.arguments("}", true)}
		}
		return &Expr{Op: "name", Text: name}
	}
	return &Expr{}
}

func (p *expressionParser) identifier() string {
	name := p.token
	if !coreIdentifier.MatchString(name) || corePrecedence[name] != 0 || name == "if" || name == "then" || name == "else" || name == "not" {
		p.fail("expected an identifier, got %q", name)
	}
	p.advance()
	return name
}

func (p *expressionParser) arguments(end string, fields bool) []*Expr {
	var args []*Expr
	if p.accept(end) {
		return args
	}
	for p.err == nil {
		if fields {
			name := p.identifier()
			p.require(":")
			args = append(args, &Expr{Op: "field", Text: name, Args: []*Expr{p.parse(1)}})
		} else {
			args = append(args, p.parse(1))
		}
		if !p.accept(",") {
			break
		}
	}
	p.require(end)
	return args
}

func validCoreString(word string) bool {
	_, ok := DecodeString(word)
	return ok
}

func (expr *Expr) usesName(name string) bool {
	if expr.Op == "name" && expr.Text == name {
		return true
	}
	for _, arg := range expr.Args {
		if arg.usesName(name) {
			return true
		}
	}
	return false
}

func CheckExpr(line Line, source string, precondition bool) error {
	expr, err := ParseExpr(source)
	if err != nil {
		return line.Errorf("%v", err)
	}
	if err := validatePrimitives(expr); err != nil {
		return line.Errorf("%v", err)
	}
	if precondition && expr.usesName("result") {
		return line.Errorf("result is out of scope before the function returns")
	}
	return nil
}

func validatePrimitives(expr *Expr) error {
	if expr == nil {
		return nil
	}
	if expr.Op == "call" {
		if err := validatePrimitiveCall(expr); err != nil {
			return err
		}
	}
	for _, arg := range expr.Args {
		if err := validatePrimitives(arg); err != nil {
			return err
		}
	}
	return nil
}

func validatePrimitiveCall(expr *Expr) error {
	switch expr.Text {
	case "forall", "exists", "count":
		if len(expr.Args) != 4 {
			return fmt.Errorf("%s(i, lo, hi, body) requires exactly 4 arguments, got %d", expr.Text, len(expr.Args))
		}
		if expr.Args[0].Op != "name" || !coreIdentifier.MatchString(expr.Args[0].Text) || reservedBinder(expr.Args[0].Text) {
			return fmt.Errorf("%s binder %q must be a valid non-reserved identifier", expr.Text, expr.Args[0].Text)
		}
	case "permutation":
		if len(expr.Args) != 2 {
			return fmt.Errorf("permutation(a, b) requires exactly 2 arguments, got %d", len(expr.Args))
		}
	}
	return nil
}

func reservedBinder(name string) bool {
	switch name {
	case "true", "false", "nil", "result", "err":
		return true
	default:
		return false
	}
}
