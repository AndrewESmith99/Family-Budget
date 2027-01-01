// Package budget manages calendar years and their budget versions.
package budget

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/AndrewESmith99/Family-Budget/internal/audit"
	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

var (
	ErrYear          = errors.New("choose a calendar year from 1900 to 2200")
	ErrDuplicateYear = errors.New("that calendar year already exists")
)

func Years(ctx context.Context, db *sql.DB) ([]int, error) {
	rows, err := db.QueryContext(ctx, "SELECT year FROM financial_years ORDER BY year DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var years []int
	for rows.Next() {
		var year int
		if err := rows.Scan(&year); err != nil {
			return nil, err
		}
		years = append(years, year)
	}
	return years, rows.Err()
}

// CreateYear starts revision zero as a draft. Publication and population
// of monthly values are separate budget operations.
func CreateYear(ctx context.Context, db *sql.DB, year int, starter bool) error {
	if !finance.ValidYear(year) {
		return ErrYear
	}
	return audit.Changes(ctx, db, func(tx audit.Tx) ([]audit.Event, error) {
		var created int
		err := tx.QueryRowContext(ctx, `INSERT INTO financial_years(year) VALUES(?)
			ON CONFLICT(year) DO NOTHING RETURNING year`, year).Scan(&created)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrDuplicateYear
		}
		if err != nil {
			return nil, err
		}
		const reason = "Original budget"
		var version int64
		err = tx.QueryRowContext(ctx, `INSERT INTO budget_versions(year,revision,reason)
			VALUES(?,0,?) RETURNING id`, year, reason).Scan(&version)
		if err != nil {
			return nil, err
		}
		events := []audit.Event{
			{EntityType: "financial_years", EntityID: strconv.Itoa(created), Action: "create", After: audit.Fields{"year": year}},
			{EntityType: "budget_versions", EntityID: strconv.FormatInt(version, 10), Action: "create", Reason: reason,
				After: audit.Fields{"year": year, "revision": 0, "status": "draft"}},
		}
		if starter {
			added, err := categories.AddStarter(ctx, tx)
			if err != nil {
				return nil, err
			}
			events = append(events, added...)
		}
		return events, nil
	})
}
