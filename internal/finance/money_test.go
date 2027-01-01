package finance

import (
	"errors"
	"math"
	"testing"
)

func TestAUD(t *testing.T) {
	for _, tc := range []struct {
		input   string
		cents   Cents
		display string
	}{
		{"0", 0, "$0.00"},
		{"-0.00", 0, "$0.00"},
		{"0.01", 1, "$0.01"},
		{"-0.09", -9, "-$0.09"},
		{"  +12.3 ", 1230, "$12.30"},
		{"001.05", 105, "$1.05"},
		{"$1,234.56", 123456, "$1,234.56"},
		{"-1234567.89", -123456789, "-$1,234,567.89"},
		{"90071992547409.93", 9007199254740993, "$90,071,992,547,409.93"},
		{"92233720368547758.07", math.MaxInt64, "$92,233,720,368,547,758.07"},
		{"-92233720368547758.08", math.MinInt64, "-$92,233,720,368,547,758.08"},
	} {
		got, err := ParseAUD(tc.input)
		if err != nil || got != tc.cents {
			t.Errorf("ParseAUD(%q) = %d, %v, want %d", tc.input, got, err, tc.cents)
		}
		if text := tc.cents.AUD(); text != tc.display {
			t.Errorf("%d cents displayed as %q, want %q", tc.cents, text, tc.display)
		}
	}
}

func TestInvalidAUD(t *testing.T) {
	for _, text := range []string{"", " \t"} {
		if _, err := ParseAUD(text); !errors.Is(err, ErrMissingAmount) {
			t.Errorf("missing amount %q returned %v", text, err)
		}
	}
	for _, text := range []string{"1.234", "0.005", "1.", "1,23", "12,34,567", "1.2.3", "1e3", "NaN", "1 000", "--4", "$", "+", "1/2"} {
		if _, err := ParseAUD(text); err == nil {
			t.Errorf("accepted invalid amount %q", text)
		}
	}
	for _, text := range []string{"92233720368547758.08", "-92233720368547758.09"} {
		if _, err := ParseAUD(text); !errors.Is(err, ErrOverflow) {
			t.Errorf("out-of-range amount %q returned %v", text, err)
		}
	}
}

func FuzzAUDRoundTrip(f *testing.F) {
	for _, n := range []int64{0, 1, -1, 100000, math.MaxInt64, math.MinInt64} {
		f.Add(n)
	}
	f.Fuzz(func(t *testing.T, n int64) {
		text := Cents(n).AUD()
		got, err := ParseAUD(text)
		if err != nil || got != Cents(n) {
			t.Fatalf("%d cents became %q then %d cents, %v", n, text, got, err)
		}
	})
}

func TestCheckedArithmetic(t *testing.T) {
	for _, tc := range []struct {
		a, b            Cents
		sum, difference Cents
		addErr, subErr  error
	}{
		{10000, 20000, 30000, -10000, nil, nil},
		{math.MaxInt64, 1, 0, math.MaxInt64 - 1, ErrOverflow, nil},
		{math.MinInt64, -1, 0, math.MinInt64 + 1, ErrOverflow, nil},
		{math.MinInt64, 1, math.MinInt64 + 1, 0, nil, ErrOverflow},
		{math.MaxInt64, -1, math.MaxInt64 - 1, 0, nil, ErrOverflow},
		{0, math.MinInt64, math.MinInt64, 0, nil, ErrOverflow},
		{math.MinInt64, math.MinInt64, 0, 0, ErrOverflow, nil},
		{-1, math.MinInt64, 0, math.MaxInt64, ErrOverflow, nil},
	} {
		if got, err := Sum(tc.a, tc.b); got != tc.sum || !errors.Is(err, tc.addErr) {
			t.Errorf("%d + %d = %d, %v, want %d, %v", tc.a, tc.b, got, err, tc.sum, tc.addErr)
		}
		if got, err := Subtract(tc.a, tc.b); got != tc.difference || !errors.Is(err, tc.subErr) {
			t.Errorf("%d - %d = %d, %v, want %d, %v", tc.a, tc.b, got, err, tc.difference, tc.subErr)
		}
	}
	if _, err := Sum(math.MaxInt64, 1, -1); !errors.Is(err, ErrOverflow) {
		t.Error("intermediate overflow was not reported")
	}
}
