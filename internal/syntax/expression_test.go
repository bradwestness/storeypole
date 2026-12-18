package syntax

import "testing"

func TestCoreExpressionPrecedence(t *testing.T) {
	expr, err := ParseExpr("if n & 1 == 0 then 0 <= n < 10 else false implies x implies y")
	if err != nil {
		t.Fatal(err)
	}
	if expr.Op != "if" || expr.Args[0].Op != "==" || expr.Args[0].Args[0].Op != "&" ||
		expr.Args[1].Op != "chain" || expr.Args[2].Op != "implies" || expr.Args[2].Args[1].Op != "implies" {
		t.Fatalf("unexpected expression tree: %+v", expr)
	}
}
