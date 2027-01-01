package finance

import (
	"testing"
	"time"
)

func TestCalendarDates(t *testing.T) {
	for _, tc := range []struct{ display, iso string }{
		{"01/01/1900", "1900-01-01"},
		{"29/02/2000", "2000-02-29"},
		{"03/04/2027", "2027-04-03"},
		{"31/12/2027", "2027-12-31"},
		{"01/01/2028", "2028-01-01"},
		{"29/02/2028", "2028-02-29"},
		{"31/12/2200", "2200-12-31"},
	} {
		for _, text := range []string{tc.display, tc.iso} {
			day, err := ParseDate(text)
			if err != nil || day.Format(AustralianDate) != tc.display || day.Format(time.DateOnly) != tc.iso {
				t.Errorf("ParseDate(%q) = %v, %v", text, day, err)
			}
		}
	}
}

func TestRejectInvalidDates(t *testing.T) {
	for _, text := range []string{
		"", "1/2/2027", "2027-1-02", "12/31/2027", "31/04/2027", "00/01/2027",
		"2027-13-01", "2027-02-29", "29/02/1900", "29/02/2100",
		"1899-12-31", "01/01/2201", "2027-01-01T00:00:00Z",
	} {
		if _, err := ParseDate(text); err == nil {
			t.Errorf("accepted invalid date %q", text)
		}
	}
}
