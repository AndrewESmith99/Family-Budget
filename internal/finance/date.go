package finance

import (
	"errors"
	"time"
)

const AustralianDate = "02/01/2006"

// ValidYear matches financial_years in migration 001.
func ValidYear(year int) bool {
	return year >= 1900 && year <= 2200
}

// ParseDate accepts Australian display dates and ISO storage dates.
// Treat the result as a calendar day without converting it between time zones.
func ParseDate(text string) (time.Time, error) {
	layout := AustralianDate
	if len(text) == 10 && text[4] == '-' {
		layout = time.DateOnly
	}
	day, err := time.Parse(layout, text)
	if err != nil || !ValidYear(day.Year()) {
		return time.Time{}, errors.New("expected a valid calendar date between 01/01/1900 and 31/12/2200")
	}
	return day, nil
}
