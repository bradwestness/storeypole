package storeypole

import (
	"fmt"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
)

type sort uint8

const (
	boolean sort = iota + 1
	integer
	failure
	textSort
	bytesSort
	floating
	bytePointer
	clockInstant
	recordSort
	localPointer
	fsRootHandle
	stdoutHandle
	httpResponseHandle
	readerHandle
	readerPointer
	netConnHandle
	asyncContextHandle
	asyncCancelHandle
	waitGroupHandle
	errorPointer
	errorValue
	errorValuePointer
	errorFieldPointer
)

type term struct {
	record  *recordDefinition
	fields  []term
	address *localRecordAddress
	code    string
	sort    sort
	bits    int
	enum    *enumDefinition
	nil     bool // A literal nil, so interface equality cannot compare error identities.
}

func app(operator string, args ...string) string {
	return "(" + operator + " " + strings.Join(args, " ") + ")"
}

func conjunction(args ...string) string { return junction("and", "true", args) }
func disjunction(args ...string) string { return junction("or", "false", args) }

func junction(op, identity string, args []string) string {
	terms := make([]string, 0, len(args))
	for _, arg := range args {
		if arg != identity {
			terms = append(terms, arg)
		}
	}
	args = terms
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

type predicateTerm struct {
	claim string
	safe  string
}

type contractValue struct {
	term
	safe string
}

type contractScope struct {
	quantifiers int
	boundVars   []string
	aux         *smtAux
	old         map[string]term
	current     map[string]term
	names       map[string]term
	overflow    overflowMode
}

func (scope contractScope) predicate(text string) (predicateTerm, error) {
	expr, err := syntax.ParseExpr(text)
	if err != nil {
		return predicateTerm{}, err
	}
	value, err := scope.lower(expr)
	if err != nil {
		return predicateTerm{}, err
	}
	if value.sort != boolean {
		return predicateTerm{}, fmt.Errorf("expected a Boolean predicate")
	}
	return predicateTerm{claim: value.code, safe: value.safe}, nil
}

func (scope contractScope) lower(expr *syntax.Expr) (contractValue, error) {
	if expr.Op == "call" {
		switch expr.Text {
		case "forall", "exists", "count":
			return scope.quantify(expr.Text, expr.Args)
		case "permutation":
			return scope.permutation(expr.Args)
		case "old":
			return scope.oldValue(expr.Args)
		}
	}
	switch expr.Op {
	case "name", "literal":
		return contractAtom(expr.Text, scope.names)
	case "member":
		return scope.member(expr)
	case "record", "list":
		return contractValue{}, fmt.Errorf("unsupported Go contract expression %q", expr.Op)
	}
	args := make([]contractValue, 0, len(expr.Args))
	for _, arg := range expr.Args {
		value, err := scope.lower(arg)
		if err != nil {
			return contractValue{}, err
		}
		args = append(args, value)
	}
	return scope.apply(expr, args)
}

func (scope contractScope) apply(expr *syntax.Expr, args []contractValue) (contractValue, error) {
	switch expr.Op {
	case "call":
		return callContractPrimitive(expr.Text, args)
	case "is", "is not":
		return contractVariant(expr, args[0])
	case "if":
		return contractChoice(args[0], args[1], args[2])
	case "chain":
		return contractChain(args)
	case "between":
		return contractBetween(args[0], args[1], args[2])
	case "not", "-":
		if len(args) == 1 {
			value, err := contractUnary(expr.Op, args[0])
			value.term = scope.wrap(value.term)
			return value, err
		}
	}
	return scope.binary(expr.Op, args[0], args[1])
}

func (scope contractScope) oldValue(args []*syntax.Expr) (contractValue, error) {
	if len(args) != 1 || scope.old == nil {
		return contractValue{}, fmt.Errorf("old requires one argument and is available only in postconditions")
	}
	scope.names, scope.old = scope.old, nil
	return scope.lower(args[0])
}

func (scope contractScope) member(expr *syntax.Expr) (contractValue, error) {
	if expr.Args[0].Op == "name" {
		if value, known := scope.names[expr.Args[0].Text+"."+expr.Text]; known {
			return contractValue{term: value, safe: "true"}, nil
		}
	}
	base, err := scope.lower(expr.Args[0])
	if err != nil {
		return contractValue{}, err
	}
	if i := base.record.index(expr.Text); i >= 0 {
		return contractValue{term: base.fields[i], safe: base.safe}, nil
	}
	return contractValue{}, fmt.Errorf("unknown Go field %q", expr.Text)
}

func callContractPrimitive(name string, args []contractValue) (contractValue, error) {
	terms, safety := make([]term, 0, len(args)), make([]string, 0, len(args))
	for _, arg := range args {
		terms, safety = append(terms, arg.term), append(safety, arg.safe)
	}
	if (name == "load" || name == "load_u8") && len(terms) == 2 {
		value, safe, err := indexedByte(terms[0], terms[1])
		return contractValue{term: value, safe: conjunction(conjunction(safety...), safe)}, err
	}
	if name == "tag" && len(terms) == 1 && terms[0].enum != nil {
		return contractValue{term: term{code: terms[0].enum.tag(terms[0].code), sort: integer}, safe: conjunction(safety...)}, nil
	}
	value, err := stringPrimitive(name, terms)
	return contractValue{term: value, safe: conjunction(safety...)}, err
}

func contractVariant(expr *syntax.Expr, operand contractValue) (contractValue, error) {
	member, known := operand.enum.member(expr.Text)
	if !known {
		return contractValue{}, fmt.Errorf("unknown enum member %q", expr.Text)
	}
	op := "="
	if expr.Op == "is not" {
		op = "distinct"
	}
	return contractValue{term: term{code: app(op, operand.code, enumCode(member.value)), sort: boolean}, safe: operand.safe}, nil
}

func contractAtom(word string, names map[string]term) (contractValue, error) {
	var value term
	switch word {
	case "true", "false":
		value = term{code: word, sort: boolean}
	case "nil":
		value = term{code: "false", sort: failure, nil: true}
	default:
		if bound, ok := names[word]; ok {
			value = bound
		} else if strings.HasPrefix(word, "b\"") {
			text, ok := bytesValue(word)
			if !ok {
				return contractValue{}, fmt.Errorf("invalid byte literal %q", word)
			}
			value = term{code: smtBytes(text), sort: bytesSort}
		} else if text, ok := syntax.DecodeString(word); ok {
			value = term{code: smtBytes(text), sort: textSort}
		} else if number, ok := syntax.ParseInteger(word); ok {
			value = term{code: integerCode(number.String()), sort: integer}
		} else if number, ok := parseFloatLiteral(word); ok {
			value = term{code: fpCode(number), sort: floating}
		} else {
			return contractValue{}, fmt.Errorf("unknown name or invalid operand %q", word)
		}
	}
	return contractValue{term: value, safe: "true"}, nil
}

func contractUnary(op string, value contractValue) (contractValue, error) {
	if op == "-" && value.sort == floating {
		return contractValue{term: term{code: app("fp.neg", value.code), sort: floating}, safe: value.safe}, nil
	}
	expected := integer
	if op == "not" {
		expected = boolean
	}
	if value.sort != expected {
		return contractValue{}, fmt.Errorf("invalid operand for %s", op)
	}
	return contractValue{term: term{code: app(op, value.code), sort: expected, bits: value.bits}, safe: value.safe}, nil
}

func contractChoice(condition, yes, no contractValue) (contractValue, error) {
	if condition.sort != boolean || yes.sort != no.sort {
		return contractValue{}, fmt.Errorf("if requires a Boolean condition and compatible branch values")
	}
	safe := conjunction(condition.safe, app("ite", condition.code, yes.safe, no.safe))
	value, err := chooseTerm(condition.code, yes.term, no.term)
	return contractValue{term: value, safe: safe}, err
}

func contractChain(values []contractValue) (contractValue, error) {
	value := values[0]
	for _, test := range values[1:] {
		var err error
		value, err = contractBinary("and", value, test)
		if err != nil {
			return contractValue{}, err
		}
	}
	return value, nil
}

func contractBetween(value, low, high contractValue) (contractValue, error) {
	lower, err := contractBinary("<=", low, value)
	if err != nil {
		return contractValue{}, err
	}
	upper, err := contractBinary("<=", value, high)
	if err != nil {
		return contractValue{}, err
	}
	return contractBinary("and", lower, upper)
}

func (scope contractScope) wrap(value term) term {
	if scope.overflow == bitVectorOverflow && value.sort == integer && value.bits > 0 {
		value.code = signedBits(asBits(value.code, value.bits), value.bits)
	}
	return value
}

func (scope contractScope) binary(op string, left, right contractValue) (contractValue, error) {
	if bitwiseOperators[op] != "" {
		if scope.overflow == unboundedOverflow {
			return contractValue{}, fmt.Errorf("bitwise operators in Go require checked or bv mode")
		}
		value, safe, err := bitwiseTerm(op, left.term, right.term, scope.overflow)
		return contractValue{term: value, safe: conjunction(left.safe, right.safe, safe)}, err
	}
	value, err := contractBinary(op, left, right)
	if err != nil || scope.overflow != bitVectorOverflow || value.sort != integer || value.bits == 0 {
		return value, err
	}
	for _, operand := range []contractValue{left, right} {
		if operand.bits != 0 && operand.bits != value.bits {
			return contractValue{}, fmt.Errorf("%s requires operands of the same integer width in bv mode", op)
		}
		if operand.bits == 0 {
			value.safe = conjunction(value.safe, bounded(operand.code, value.bits))
		}
	}
	value.term = scope.wrap(value.term)
	return value, nil
}

func contractBinary(op string, left, right contractValue) (contractValue, error) {
	value, err := binaryTerm(op, left.term, right.term)
	if err != nil {
		return contractValue{}, err
	}
	rightSafe := right.safe
	switch op {
	case "and", "implies":
		rightSafe = implication(left.code, rightSafe)
	case "or":
		rightSafe = implication(app("not", left.code), rightSafe)
	case "/", "%":
		if value.sort == integer {
			rightSafe = conjunction(rightSafe, app("distinct", right.code, "0"))
		}
	}
	return contractValue{term: value, safe: conjunction(left.safe, rightSafe)}, nil
}

func implication(guard, claim string) string {
	if claim == "true" || guard == "true" {
		return claim
	}
	return app("=>", guard, claim)
}

func binaryTerm(op string, left, right term) (term, error) {
	if isHostHandle(left.sort) || isHostHandle(right.sort) {
		return handleEquality(op, left, right)
	}
	if left.record != nil || right.record != nil {
		return recordEquality(op, left, right)
	}
	if left.sort == floating || right.sort == floating {
		return floatOperation(op, left, right)
	}
	if op == "==" || op == "!=" {
		if left.sort != right.sort || ((left.sort == failure || left.sort == errorPointer) && !left.nil && !right.nil) {
			return term{}, fmt.Errorf("%s requires compatible values or an error compared with nil", op)
		}
		return term{code: app(logicOperator[op], left.code, right.code), sort: boolean}, nil
	}
	return primitiveBinary(op, left, right)
}

func handleEquality(op string, left, right term) (term, error) {
	if left.sort != right.sort || (!left.nil && !right.nil) || (op != "==" && op != "!=") {
		return term{}, fmt.Errorf("a host handle can only be compared with nil")
	}
	return term{code: app(logicOperator[op], left.code, right.code), sort: boolean}, nil
}

func primitiveBinary(op string, left, right term) (term, error) {
	input, output := integer, integer
	switch op {
	case "and", "or", "implies":
		input, output = boolean, boolean
	case "<", "<=", ">", ">=":
		output = boolean
	case "+", "-", "*", "/", "%":
	default:
		return term{}, fmt.Errorf("unsupported Go contract operator %q", op)
	}
	if left.sort != input || right.sort != input {
		return term{}, fmt.Errorf("invalid operands for %s", op)
	}
	if op == "/" || op == "%" {
		return term{code: integerDivision(op, left.code, right.code), sort: integer, bits: expressionWidth(left, right)}, nil
	}
	if mapped := logicOperator[op]; mapped != "" {
		op = mapped
	}
	return term{code: app(op, left.code, right.code), sort: output, bits: expressionWidth(left, right)}, nil
}

func recordEquality(op string, left, right term) (term, error) {
	if (op != "==" && op != "!=") || left.record == nil || left.record != right.record {
		return term{}, fmt.Errorf("%s requires records of the same Go type", op)
	}
	var fields []string
	for i, value := range left.fields {
		equal, err := binaryTerm("==", value, right.fields[i])
		if err != nil {
			return term{}, err
		}
		fields = append(fields, equal.code)
	}
	code := conjunction(fields...)
	if op == "!=" {
		code = app("not", code)
	}
	return term{code: code, sort: boolean}, nil
}

var logicOperator = map[string]string{"==": "=", "!=": "distinct", "implies": "=>"}

func expressionWidth(left, right term) int {
	if left.bits == 0 || left.bits == right.bits {
		return right.bits
	}
	if right.bits == 0 {
		return left.bits
	}
	return max(left.bits, right.bits)
}

func chooseTerm(condition string, yes, no term) (term, error) {
	if yes.record == nil && no.record == nil {
		return term{code: app("ite", condition, yes.code, no.code), sort: yes.sort,
			bits: expressionWidth(yes, no), nil: yes.nil && no.nil, enum: yes.enum}, nil
	}
	if yes.record == nil || yes.record != no.record {
		return term{}, fmt.Errorf("conditional branches require the same record type")
	}
	result := term{sort: recordSort, record: yes.record}
	for i, value := range yes.fields {
		chosen, err := chooseTerm(condition, value, no.fields[i])
		if err != nil {
			return term{}, err
		}
		result.fields = append(result.fields, chosen)
	}
	return result, nil
}

func isHostHandle(ty sort) bool {
	return ty == fsRootHandle || ty == stdoutHandle || ty == httpResponseHandle ||
		ty == netConnHandle || ty == asyncContextHandle || ty == asyncCancelHandle
}
