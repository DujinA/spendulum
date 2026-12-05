package entry

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/DujinA/spendulum/backend/internal/category"
	"github.com/DujinA/spendulum/backend/internal/fx"
	"github.com/DujinA/spendulum/backend/internal/platform/namekey"
)

const KeyLifetime = 24 * time.Hour

// A RuleError is a request that breaks a rule of the domain; its message is shown to the user.
type RuleError string

func (e RuleError) Error() string { return string(e) }

const (
	ErrUnknownKind       RuleError = "The kind must be expense or income."
	ErrIncomeNotPositive RuleError = "An income must be more than 0."
	ErrExpenseZero       RuleError = "An expense must not be 0."
	ErrCategoryRequired  RuleError = "A category is required."
	ErrUnknownCategory   RuleError = "The category does not exist or is of the other kind."
	ErrEntryDateRequired RuleError = "An entry date is required."
	ErrKeyReused         RuleError = "This Idempotency-Key was already used for a different entry."
	ErrKeyEntryDeleted   RuleError = "The entry this Idempotency-Key recorded was deleted."
	ErrVendorNameBlank   RuleError = "A vendor name needs at least one letter or digit."
	ErrUnknownCurrency   RuleError = "The currency is not one the exchange-rate provider supports."

	ErrUnknownDisplayCurrency RuleError = "The display currency is not one the exchange-rate provider supports."
)

var ErrNotFound = errors.New("entry: not found")

type Entry struct {
	ID           uuid.UUID
	Kind         category.Kind
	Amount       int64
	Currency     string
	CategoryID   uuid.UUID
	CategoryName string
	VendorID     uuid.UUID
	VendorName   string
	EntryDate    time.Time
	Note         string
	CreatedAt    time.Time
	// Converted is nil unless a list asked for a display currency and the entry date has a rate.
	Converted *Converted
}

// Converted is an amount in the display currency, rounded for display only (#10).
type Converted struct {
	Amount   int64
	Currency string
	// RateDate is zero when nothing was converted, and on a total that is not provisional.
	RateDate    time.Time
	Provisional bool
}

// NewEntry is what the user records; an empty currency is the primary currency, and an empty vendor name is no vendor.
type NewEntry struct {
	Kind       category.Kind
	Amount     int64
	Currency   string
	CategoryID uuid.UUID
	VendorName string
	EntryDate  time.Time
	Note       string
}

func (n NewEntry) normalized() (NewEntry, error) {
	c, err := Change{Amount: n.Amount, Currency: n.Currency, CategoryID: n.CategoryID, VendorName: n.VendorName, EntryDate: n.EntryDate, Note: n.Note}.normalized(n.Kind)
	if err != nil {
		return NewEntry{}, err
	}

	n.VendorName, n.Note = c.VendorName, c.Note

	return n, nil
}

// Change is an edit of an entry: the kind never changes, an empty currency keeps the entry's own, and an empty vendor name is no vendor.
type Change struct {
	Amount     int64
	Currency   string
	CategoryID uuid.UUID
	VendorName string
	EntryDate  time.Time
	Note       string
}

func (c Change) normalized(kind category.Kind) (Change, error) {
	c.VendorName = strings.TrimSpace(c.VendorName)
	c.Note = strings.TrimSpace(c.Note)

	switch {
	case kind != category.Expense && kind != category.Income:
		return Change{}, ErrUnknownKind
	case kind == category.Income && c.Amount <= 0:
		return Change{}, ErrIncomeNotPositive
	case kind == category.Expense && c.Amount == 0:
		return Change{}, ErrExpenseZero
	case c.Amount < -9007199254740991 || c.Amount > 9007199254740991:
		return Change{}, RuleError("The amount is outside the supported range.")
	case c.CategoryID == uuid.Nil:
		return Change{}, ErrCategoryRequired
	case c.EntryDate.IsZero():
		return Change{}, ErrEntryDateRequired
	case c.VendorName != "" && namekey.Of(c.VendorName) == "":
		return Change{}, ErrVendorNameBlank
	}

	return c, nil
}

// fingerprint tells a retry of a request from a different request under the same key.
func (n NewEntry) fingerprint() []byte {
	h := sha256.New()
	h.Write([]byte(n.Kind))
	h.Write([]byte{0})
	_ = binary.Write(h, binary.BigEndian, n.Amount)
	h.Write(n.CategoryID[:])
	h.Write([]byte(n.EntryDate.Format(time.DateOnly)))
	h.Write([]byte{0})
	h.Write([]byte(n.Note))

	// Appended only when set, so a request without a vendor keeps the hash keys stored before vendors existed.
	if n.VendorName != "" {
		h.Write([]byte{0})
		h.Write([]byte(n.VendorName))
		h.Write([]byte{0})
	}

	// Likewise only for a currency other than the primary one, which Create clears.
	if n.Currency != "" {
		h.Write([]byte{1})
		h.Write([]byte(n.Currency))
	}

	return h.Sum(nil)
}

// A Filter narrows the list to the entries that match every field it sets; its zero value matches every entry.
type Filter struct {
	// Text matches the vendor name, category name or note, ignoring case and diacritics, and, when it is a number, the amount as typed.
	Text        string
	Kind        category.Kind
	CategoryIDs []uuid.UUID
	VendorID    uuid.UUID
	// From and To are entry dates, both included.
	From, To    time.Time
	RefundsOnly bool
}

func (f Filter) check() error {
	if f.Kind != "" && f.Kind != category.Expense && f.Kind != category.Income {
		return ErrUnknownKind
	}

	return nil
}

var (
	plainNumber   = regexp.MustCompile(`^\d+(\.\d+)?$`)
	groupedNumber = regexp.MustCompile(`^\d{1,3}(,\d{3})+(\.\d+)?$`)
)

// number is the text as a decimal number, with commas grouping thousands as the list shows amounts; empty when it does not read as one.
func (f Filter) number() string {
	// Amounts match ignoring their sign, so a typed sign, such as the list's "−" on a refund, is ignored too.
	text := strings.TrimLeft(strings.TrimSpace(f.Text), "-−+")

	switch {
	case plainNumber.MatchString(text):
		return text
	case groupedNumber.MatchString(text):
		return strings.ReplaceAll(text, ",", "")
	default:
		return ""
	}
}

// A Total is the number of matching entries of one kind and currency and the sum of their amounts as typed; refunds lower an expense total.
type Total struct {
	Kind     category.Kind
	Currency string
	Count    int
	Amount   int64
}

// A DayTotal is a Total of the entries of one entry date, which all convert at that date's rate.
type DayTotal struct {
	Kind      category.Kind
	Currency  string
	EntryDate time.Time
	Count     int
	Amount    int64
}

// A DisplayTotal sums one kind in the display currency; it is provisional when any of its amounts is.
type DisplayTotal struct {
	Converted

	Kind category.Kind
}

type Summary struct {
	Count         int
	Totals        []Total
	DisplayTotals []DisplayTotal
}

// typedTotals sums days, ordered by kind, currency and entry date, per kind and currency.
func typedTotals(days []DayTotal) []Total {
	out := []Total{}

	for _, d := range days {
		if n := len(out); n > 0 && out[n-1].Kind == d.Kind && out[n-1].Currency == d.Currency {
			out[n-1].Count += d.Count
			out[n-1].Amount += d.Amount

			continue
		}

		out = append(out, Total{Kind: d.Kind, Currency: d.Currency, Count: d.Count, Amount: d.Amount})
	}

	return out
}

// displayTotals answers each kind's total in the display currency, expense first; a kind with an amount that does not convert has none.
func displayTotals(book *fx.RateBook, days []DayTotal, display string) ([]DisplayTotal, error) {
	out := []DisplayTotal{}

	for _, kind := range []category.Kind{category.Expense, category.Income} {
		total, ok, err := kindTotal(book, days, kind, display)
		if err != nil {
			return nil, err
		}

		if ok {
			out = append(out, total)
		}
	}

	return out, nil
}

// kindTotal adds the kind's amounts converted at full precision and rounds the sum once (#10).
func kindTotal(book *fx.RateBook, days []DayTotal, kind category.Kind, display string) (DisplayTotal, bool, error) {
	sum, found := new(big.Rat), false
	total := DisplayTotal{Kind: kind, Currency: display}

	for _, d := range days {
		if d.Kind != kind {
			continue
		}

		c, err := book.Convert(d.Amount, d.Currency, display, d.EntryDate)

		switch {
		case unconvertible(err):
			return DisplayTotal{}, false, nil
		case err != nil:
			return DisplayTotal{}, false, fmt.Errorf("entry: convert a total: %w", err)
		}

		sum.Add(sum, c.Amount)
		found = true

		if c.Provisional && (!total.Provisional || c.RateDate.Before(total.RateDate)) {
			total.Provisional, total.RateDate = true, c.RateDate
		}
	}

	amount, err := fx.Round(sum)

	switch {
	case !found, unconvertible(err):
		return DisplayTotal{}, false, nil
	case err != nil:
		return DisplayTotal{}, false, fmt.Errorf("entry: round a total: %w", err)
	}

	total.Amount = amount

	return total, true, nil
}

// converted is the entry's amount in the display currency; false while its date has no rate.
func converted(book *fx.RateBook, e Entry, display string) (Converted, bool, error) {
	c, err := book.Convert(e.Amount, e.Currency, display, e.EntryDate)
	if err == nil {
		var amount int64
		if amount, err = fx.Round(c.Amount); err == nil {
			return Converted{Amount: amount, Currency: display, RateDate: c.RateDate, Provisional: c.Provisional}, true, nil
		}
	}

	if unconvertible(err) {
		return Converted{}, false, nil
	}

	return Converted{}, false, fmt.Errorf("entry: convert: %w", err)
}

// An amount without a rate yet, or too large once converted, stays unconverted rather than failing the whole list.
func unconvertible(err error) bool {
	return errors.Is(err, fx.ErrNoRate) || errors.Is(err, fx.ErrUnknownCurrency) || errors.Is(err, fx.ErrOutOfRange)
}

// Cursor is the position after the last entry of a page, in list order.
type Cursor struct {
	EntryDate time.Time
	CreatedAt time.Time
	ID        uuid.UUID
}

type Page struct {
	Entries []Entry
	Next    *Cursor
}
