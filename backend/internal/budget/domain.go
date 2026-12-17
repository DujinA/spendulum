package budget

import (
	"errors"
	"time"
)

type RuleError string

func (e RuleError) Error() string { return string(e) }

const (
	ErrAmountRequired  RuleError = "An amount is required."
	ErrNegativeAmount  RuleError = "A budget target must be 0 or more."
	ErrAmountTooLarge  RuleError = "The amount is outside the supported range."
	ErrUnknownCurrency RuleError = "The currency is not one the exchange-rate provider supports."
)

var ErrCategoryNotFound = errors.New("budget: category not found")

const maxAmount = 1<<53 - 1

type Target struct {
	Amount   int64
	Currency string
}

func (t Target) check() error {
	switch {
	case t.Amount < 0:
		return ErrNegativeAmount
	case t.Amount > maxAmount:
		return ErrAmountTooLarge
	}

	return nil
}

// Version applies from StartMonth, the first day of a month, until the next version starts; a nil Target is "no target".
type Version struct {
	StartMonth time.Time
	Target     *Target
}

// hasTargetFrom takes the versions newest first.
func hasTargetFrom(versions []Version, month time.Time) bool {
	for _, v := range versions {
		if v.Target != nil {
			return true
		}

		if !v.StartMonth.After(month) {
			return false
		}
	}

	return false
}
