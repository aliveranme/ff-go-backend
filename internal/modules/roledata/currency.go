package roledata

import (
	"fmt"
	"math"
)

// Currency returns the balance stored in Doc[name], or 0 when the field is
// absent or not numeric.
func (r *Role) Currency(name string) int64 {
	if name == "" {
		return 0
	}
	return r.Int(name)
}

// currencyAbsMax 与 wallet.MaxValue / 存档数值上限一致；所有货币写入都不得
// 超过该上限（G4-92/G7-471）。
const currencyAbsMax int64 = 1_000_000_000_000

// AddCurrency adds delta to the balance in Doc[name].
//
// A negative delta spends and returns ErrInsufficientCurrency if the balance
// would go below zero. A positive max caps the resulting balance when max > 0;
// max is ignored for spending. The returned value is the new balance.
func (r *Role) AddCurrency(name string, delta int64, max int64) (int64, error) {
	current, err := r.currencyValue(name)
	if err != nil {
		return 0, err
	}
	if delta == 0 {
		return current, nil
	}

	next, overflow := addInt64(current, delta)
	if overflow {
		if delta < 0 {
			return 0, fmt.Errorf("roledata: adding %d to currency %q: %w", delta, name, ErrInsufficientCurrency)
		}
		next = math.MaxInt64
	}
	if next < 0 {
		return 0, fmt.Errorf("roledata: spending %d from currency %q (balance %d): %w", -delta, name, current, ErrInsufficientCurrency)
	}
	if delta > 0 {
		limit := max
		if limit <= 0 || limit > currencyAbsMax {
			limit = currencyAbsMax
		}
		if next > limit {
			next = limit
		}
	}
	r.SetInt(name, next)
	return next, nil
}

// SpendCurrency subtracts amount from Doc[name]. Non-positive amounts are a
// no-op. It returns ErrInsufficientCurrency and leaves the balance untouched
// when the balance is too low.
func (r *Role) SpendCurrency(name string, amount int64) (int64, error) {
	current, err := r.currencyValue(name)
	if err != nil {
		return 0, err
	}
	if amount <= 0 {
		return current, nil
	}
	if current < amount {
		return 0, fmt.Errorf("roledata: spending %d from currency %q (balance %d): %w", amount, name, current, ErrInsufficientCurrency)
	}
	next := current - amount
	r.SetInt(name, next)
	return next, nil
}

// currencyValue reads a currency field, rejecting fields that exist but are not
// integral numbers so an update cannot silently replace unknown data.
func (r *Role) currencyValue(name string) (int64, error) {
	if name == "" {
		return 0, fmt.Errorf("roledata: empty currency name: %w", ErrInvalidKey)
	}
	value, ok := r.Doc[name]
	if !ok {
		return 0, nil
	}
	n, ok := asInt64(value)
	if !ok {
		return 0, fmt.Errorf("roledata: currency %q is %T, want integer: %w", name, value, ErrUnsupportedShape)
	}
	return n, nil
}

// addInt64 reports whether a+b overflowed. On overflow the sum is meaningless.
func addInt64(a, b int64) (int64, bool) {
	sum := a + b
	if (b > 0 && sum < a) || (b < 0 && sum > a) {
		return 0, true
	}
	return sum, false
}
