package budget

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/AndrewESmith99/Family-Budget/internal/audit"
	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

var (
	ErrRollover        = errors.New("choose a published source budget, a new calendar year and a valid rollover method")
	ErrDuplicateSource = errors.New("source and target years must be different")
)

type RolloverMode string

const (
	Unchanged RolloverMode = "unchanged"
	Adjusted  RolloverMode = "adjusted"
	Blank     RolloverMode = "blank"
)

type RolloverPreview struct {
	SourceYear, SourceRevision, TargetYear int
	Mode                                   RolloverMode
	Percent                                string
	Amounts                                Values
	Rows                                   int
}

func PreviewGrid(ctx context.Context, db *sql.DB, p RolloverPreview) (Grid, error) {
	source, err := RevisionGrid(ctx, db, p.SourceYear, p.SourceRevision)
	if err != nil {
		return Grid{}, err
	}
	list := make([]categories.Category, 0, len(source.Rows))
	for _, row := range source.Rows {
		list = append(list, row.Category)
	}
	return calculate(list, p.Amounts)
}

func PreviewRollover(ctx context.Context, db *sql.DB, sourceYear, sourceRevision, targetYear int, mode RolloverMode, percent string) (RolloverPreview, error) {
	out := RolloverPreview{SourceYear: sourceYear, SourceRevision: sourceRevision, TargetYear: targetYear, Mode: mode, Percent: strings.TrimSpace(percent)}
	if !finance.ValidYear(sourceYear) || !finance.ValidYear(targetYear) {
		return out, ErrRollover
	}
	if sourceYear == targetYear {
		return out, ErrDuplicateSource
	}
	var exists bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM financial_years WHERE year=?)", targetYear).Scan(&exists); err != nil {
		return out, err
	}
	if exists {
		return out, ErrDuplicateYear
	}
	if mode != Unchanged && mode != Adjusted && mode != Blank {
		return out, ErrRollover
	}
	if mode == Adjusted {
		if _, err := finance.AdjustBudget(0, out.Percent); err != nil {
			return out, ErrRollover
		}
	}
	grid, err := RevisionGrid(ctx, db, sourceYear, sourceRevision)
	if err != nil || !grid.Published {
		return out, ErrRollover
	}
	out.Amounts = make(Values)
	for _, row := range grid.Rows {
		if !row.Leaf {
			continue
		}
		out.Rows++
		months := make([]finance.Cents, 12)
		for i, cents := range row.Months {
			switch mode {
			case Unchanged:
				months[i] = cents
			case Adjusted:
				months[i], err = finance.AdjustBudget(cents, out.Percent)
				if err != nil {
					return out, err
				}
			case Blank:
				months[i] = 0
			}
		}
		out.Amounts[row.ID] = months
	}
	return out, nil
}

// Rollover atomically creates a new year and revision-zero draft from a
// published source snapshot. Blank mode preserves categories with zero values.
func Rollover(ctx context.Context, db *sql.DB, preview RolloverPreview) error {
	if preview.SourceYear == preview.TargetYear {
		return ErrDuplicateSource
	}
	if !finance.ValidYear(preview.TargetYear) || len(preview.Amounts) == 0 {
		return ErrRollover
	}
	reason := fmt.Sprintf("Rollover from %d revision %d · %s", preview.SourceYear, preview.SourceRevision, preview.Mode)
	if preview.Mode == Adjusted {
		reason += " " + preview.Percent + "%"
	}
	return audit.Changes(ctx, db, func(tx audit.Tx) ([]audit.Event, error) {
		var sourceID int64
		var status string
		if err := tx.QueryRowContext(ctx, `SELECT id,status FROM budget_versions WHERE year=? AND revision=?`, preview.SourceYear, preview.SourceRevision).Scan(&sourceID, &status); err != nil {
			return nil, err
		}
		if status != "published" {
			return nil, ErrRollover
		}
		var created int
		err := tx.QueryRowContext(ctx, "INSERT INTO financial_years(year) VALUES(?) ON CONFLICT(year) DO NOTHING RETURNING year", preview.TargetYear).Scan(&created)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrDuplicateYear
		}
		if err != nil {
			return nil, err
		}
		var version int64
		if err := tx.QueryRowContext(ctx, `INSERT INTO budget_versions(year,revision,reason) VALUES(?,0,?) RETURNING id`, created, reason).Scan(&version); err != nil {
			return nil, err
		}
		events := []audit.Event{
			{EntityType: "financial_years", EntityID: strconv.Itoa(created), Action: "create", After: audit.Fields{"year": created}},
			{EntityType: "budget_versions", EntityID: strconv.FormatInt(version, 10), Action: "create", Reason: reason, After: audit.Fields{"year": created, "revision": 0, "status": "draft"}},
		}
		for category, months := range preview.Amounts {
			if len(months) != 12 {
				return nil, ErrIncomplete
			}
			for i, cents := range months {
				if cents < 0 {
					return nil, ErrAmount
				}
				if _, err := tx.ExecContext(ctx, "INSERT INTO budget_amounts(version_id,category_id,month,cents) VALUES(?,?,?,?)", version, category, i+1, cents); err != nil {
					return nil, err
				}
				events = append(events, audit.Event{EntityType: "budget_amounts", EntityID: fmt.Sprintf("%d:%d:%d", version, category, i+1), Action: "create",
					After: audit.Fields{"version_id": version, "category_id": category, "month": i + 1, "cents": cents}})
			}
		}
		return events, nil
	})
}
