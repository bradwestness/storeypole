// Package refund demonstrates a Storeypole example table paired with Go source.
package refund

//go:generate go tool storeypole generate refund.go.v.md

// CanRefund reports whether amount fits within the remaining captured balance.
func CanRefund(amount, captured, refunded int64) bool {
	return amount > 0 && refunded >= 0 && refunded <= captured && amount <= captured-refunded
}
