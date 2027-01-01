// Package finance implements Stage 1 calculations independently of storage and HTTP.
package finance

import (
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Cents represents a signed amount in Australian cents.
type Cents int64

var (
	ErrMissingAmount = errors.New("amount is missing")
	ErrOverflow      = errors.New("amount exceeds the range of signed 64-bit cents")
)

var audPattern = regexp.MustCompile(`^([+-]?)\$?([0-9]+|[0-9]{1,3}(?:,[0-9]{3})+)(?:\.([0-9]{1,2}))?$`)

// ParseAUD accepts plain dollars or a formatted AUD amount. Never round an
// entered amount or infer a zero for a missing workbook value.
func ParseAUD(text string) (Cents, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, ErrMissingAmount
	}
	parts := audPattern.FindStringSubmatch(text)
	if parts == nil {
		return 0, errors.New("expected an AUD amount with at most two decimal places")
	}
	dollars := strings.ReplaceAll(parts[2], ",", "")
	fraction := (parts[3] + "00")[:2]
	// Parse the sign and both components together so MinInt64 is representable.
	n, err := strconv.ParseInt(parts[1]+dollars+fraction, 10, 64)
	if err != nil {
		return 0, ErrOverflow
	}
	return Cents(n), nil
}

// AUD formats amounts for display, including thousands separators and cents.
func (c Cents) AUD() string {
	digits := strconv.FormatInt(int64(c), 10)
	prefix := "$"
	if c < 0 {
		prefix = "-$"
		digits = digits[1:]
	}
	for len(digits) < 3 {
		digits = "0" + digits
	}
	dollars, fraction := digits[:len(digits)-2], digits[len(digits)-2:]
	for i := len(dollars) - 3; i > 0; i -= 3 {
		dollars = dollars[:i] + "," + dollars[i:]
	}
	return prefix + dollars + "." + fraction
}

// Sum fails if any running total would overflow.
func Sum(amounts ...Cents) (Cents, error) {
	var total Cents
	for _, amount := range amounts {
		if (amount > 0 && total > math.MaxInt64-amount) ||
			(amount < 0 && total < math.MinInt64-amount) {
			return 0, ErrOverflow
		}
		total += amount
	}
	return total, nil
}

func Subtract(a, b Cents) (Cents, error) {
	// Negating b to use Sum would overflow for MinInt64.
	if (b > 0 && a < math.MinInt64+b) || (b < 0 && a > math.MaxInt64+b) {
		return 0, ErrOverflow
	}
	return a - b, nil
}
