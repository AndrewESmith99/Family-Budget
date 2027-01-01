package budget

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/AndrewESmith99/Family-Budget/internal/audit"
	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

var (
	ErrStale     = errors.New("the draft or categories have changed")
	ErrPublished = errors.New("the original budget is already published")
	errUnchanged = errors.New("no draft changes")
)

type original struct {
	id        int64
	published bool
	list      []categories.Category
	stored    Values
	stamp     string
}

func loadOriginal(ctx context.Context, tx audit.Tx, year int) (original, error) {
	var o original
	err := tx.QueryRowContext(ctx, `SELECT id,status='published' FROM budget_versions
		WHERE year=? AND revision=0`, year).Scan(&o.id, &o.published)
	if err != nil {
		return o, err
	}
	o.list, err = categories.List(ctx, tx)
	if err != nil {
		return o, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT category_id,month,cents,
		migration_run_id IS NOT NULL OR source_cell IS NOT NULL
		FROM budget_amounts WHERE version_id=? ORDER BY category_id,month`, o.id)
	if err != nil {
		return o, err
	}
	defer rows.Close()
	o.stored = make(Values)
	for rows.Next() {
		var id int64
		var month int
		var amount finance.Cents
		var imported bool
		if err := rows.Scan(&id, &month, &amount, &imported); err != nil {
			return o, err
		}
		if imported && !o.published {
			return o, errors.New("cannot edit an imported draft as a manual budget")
		}
		if month != len(o.stored[id])+1 {
			return o, ErrIncomplete
		}
		o.stored[id] = append(o.stored[id], amount)
	}
	if err := rows.Err(); err != nil {
		return o, err
	}
	for _, months := range o.stored {
		if len(months) != 12 {
			return o, ErrIncomplete
		}
	}
	// Bind review and editing to the same version, category tree and saved
	// amounts. Compare again inside the write transaction, even after restart.
	h := sha256.New()
	if err := json.NewEncoder(h).Encode([]any{o.id, o.list, o.stored}); err != nil {
		return o, err
	}
	o.stamp = fmt.Sprintf("%x", h.Sum(nil))
	return o, nil
}

// Original reads a consistent revision-zero snapshot. Only a new manual
// draft row receives visible zero defaults. Publication requires saved rows.
func Original(ctx context.Context, db *sql.DB, year int) (Grid, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Grid{}, err
	}
	defer tx.Rollback()
	o, err := loadOriginal(ctx, tx, year)
	if err != nil {
		return Grid{}, err
	}
	complete := len(o.stored) > 0
	if !o.published {
		for _, c := range o.list {
			if c.CheckLeaf() == nil && o.stored[c.ID] == nil {
				o.stored[c.ID] = make([]finance.Cents, 12)
				complete = false
			}
		}
	} else if !complete {
		return Grid{}, ErrIncomplete
	}
	grid, err := calculate(o.list, o.stored)
	if err != nil {
		return Grid{}, err
	}
	grid.Year, grid.Published, grid.Complete, grid.Stamp = year, o.published, complete, o.stamp
	return grid, nil
}

func editable(ctx context.Context, tx audit.Tx, year int, stamp string) (original, error) {
	o, err := loadOriginal(ctx, tx, year)
	if err != nil {
		return o, err
	}
	if o.published {
		return o, ErrPublished
	}
	if stamp != o.stamp {
		return o, ErrStale
	}
	return o, nil
}

func (o original) validate(values Values) error {
	expected := 0
	for _, c := range o.list {
		if c.CheckLeaf() != nil {
			continue
		}
		expected++
		if len(values[c.ID]) != 12 {
			return ErrIncomplete
		}
	}
	if expected == 0 || len(values) != expected {
		return ErrIncomplete
	}
	_, err := calculate(o.list, values)
	return err
}

// SaveOriginal saves a complete editable draft, including explicit zeroes.
// Repeated reviews of an unchanged draft need no financial or audit writes.
func SaveOriginal(ctx context.Context, db *sql.DB, year int, stamp string, values Values) error {
	err := audit.Changes(ctx, db, func(tx audit.Tx) ([]audit.Event, error) {
		o, err := editable(ctx, tx, year, stamp)
		if err != nil {
			return nil, err
		}
		if err := o.validate(values); err != nil {
			return nil, err
		}
		var events []audit.Event
		for _, c := range o.list {
			old := o.stored[c.ID]
			for i, amount := range values[c.ID] {
				if i < len(old) && old[i] == amount {
					continue
				}
				event := audit.Event{EntityType: "budget_amounts", EntityID: fmt.Sprintf("%d:%d:%d", o.id, c.ID, i+1),
					Action: "create", After: audit.Fields{"cents": amount, "month": i + 1, "category_id": c.ID, "version_id": o.id}}
				if i < len(old) {
					event.Action = "edit"
					event.Before = audit.Fields{"cents": old[i]}
				}
				result, err := tx.ExecContext(ctx, `INSERT INTO budget_amounts(version_id,category_id,month,cents)
					VALUES(?,?,?,?) ON CONFLICT(version_id,category_id,month) DO UPDATE SET cents=excluded.cents`,
					o.id, c.ID, i+1, amount)
				if err != nil {
					return nil, err
				}
				if n, err := result.RowsAffected(); err != nil || n != 1 {
					return nil, errors.New("expected one budget amount write")
				}
				events = append(events, event)
			}
		}
		if len(events) == 0 {
			return nil, errUnchanged
		}
		return events, nil
	})
	if errors.Is(err, errUnchanged) {
		return nil
	}
	return err
}

// PublishOriginal locks precisely the reviewed values. Publication never
// accepts replacement amounts from the browser or fills missing months.
func PublishOriginal(ctx context.Context, db *sql.DB, year int, stamp string) error {
	return audit.Change(ctx, db, func(tx audit.Tx) (audit.Event, error) {
		o, err := editable(ctx, tx, year, stamp)
		if err != nil {
			return audit.Event{}, err
		}
		if err := o.validate(o.stored); err != nil {
			return audit.Event{}, err
		}
		var reason string
		err = tx.QueryRowContext(ctx, `UPDATE budget_versions SET status='published'
			WHERE id=? AND revision=0 AND status='draft'
			AND NOT EXISTS (SELECT 1 FROM budget_versions WHERE year=? AND status='published')
			RETURNING reason`, o.id, year).Scan(&reason)
		if errors.Is(err, sql.ErrNoRows) {
			return audit.Event{}, ErrStale
		}
		return audit.Event{EntityType: "budget_versions", EntityID: strconv.FormatInt(o.id, 10),
			Action: "publish", Reason: reason,
			Before: audit.Fields{"year": year, "revision": 0, "status": "draft"},
			After:  audit.Fields{"year": year, "revision": 0, "status": "published", "contingency_bps": 1000}}, err
	})
}
