package budget

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/AndrewESmith99/Family-Budget/internal/audit"
	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

var (
	ErrStale     = errors.New("the draft or categories have changed")
	ErrPublished = errors.New("the original budget is already published")
	ErrReason    = errors.New("enter a reason of 1 to 500 characters")
	ErrDraft     = errors.New("a draft already exists for this year")
	errUnchanged = errors.New("no draft changes")
)

type original struct {
	id        int64
	revision  int
	reason    string
	published bool
	list      []categories.Category
	stored    Values
	stamp     string
}

func loadOriginal(ctx context.Context, tx audit.Tx, year, revision int) (original, error) {
	var o original
	err := tx.QueryRowContext(ctx, `SELECT id,revision,reason,status='published' FROM budget_versions
		WHERE year=? AND revision=?`, year, revision).Scan(&o.id, &o.revision, &o.reason, &o.published)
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
	// Used is derived from the amount rows themselves. Including it would
	// invalidate the stamp after the draft's first save.
	list := append([]categories.Category(nil), o.list...)
	for i := range list {
		list[i].Used = false
	}
	if err := json.NewEncoder(h).Encode([]any{o.id, list, o.stored}); err != nil {
		return o, err
	}
	o.stamp = fmt.Sprintf("%x", h.Sum(nil))
	return o, nil
}

// Original reads a consistent revision-zero snapshot. Only a new manual
// draft row receives visible zero defaults. Publication requires saved rows.
func Original(ctx context.Context, db *sql.DB, year int) (Grid, error) {
	return RevisionGrid(ctx, db, year, 0)
}

func RevisionGrid(ctx context.Context, db *sql.DB, year, revision int) (Grid, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Grid{}, err
	}
	defer tx.Rollback()
	o, err := loadOriginal(ctx, tx, year, revision)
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
	grid.Year, grid.Revision, grid.Reason, grid.Published, grid.Complete, grid.Stamp = year, o.revision, o.reason, o.published, complete, o.stamp
	return grid, nil
}

func editable(ctx context.Context, tx audit.Tx, year, revision int, stamp string) (original, error) {
	o, err := loadOriginal(ctx, tx, year, revision)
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
	return SaveRevision(ctx, db, year, 0, stamp, values)
}

func SaveRevision(ctx context.Context, db *sql.DB, year, revision int, stamp string, values Values) error {
	err := audit.Changes(ctx, db, func(tx audit.Tx) ([]audit.Event, error) {
		o, err := editable(ctx, tx, year, revision, stamp)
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
	return PublishRevision(ctx, db, year, 0, stamp)
}

func PublishRevision(ctx context.Context, db *sql.DB, year, revision int, stamp string) error {
	return audit.Change(ctx, db, func(tx audit.Tx) (audit.Event, error) {
		o, err := editable(ctx, tx, year, revision, stamp)
		if err != nil {
			return audit.Event{}, err
		}
		if err := o.validate(o.stored); err != nil {
			return audit.Event{}, err
		}
		var reason string
		err = tx.QueryRowContext(ctx, `UPDATE budget_versions SET status='published'
			WHERE id=? AND revision=? AND status='draft'
			AND NOT EXISTS (SELECT 1 FROM budget_versions WHERE year=? AND status='published' AND revision>?)
			RETURNING reason`, o.id, revision, year, revision).Scan(&reason)
		if errors.Is(err, sql.ErrNoRows) {
			return audit.Event{}, ErrStale
		}
		return audit.Event{EntityType: "budget_versions", EntityID: strconv.FormatInt(o.id, 10),
			Action: "publish", Reason: reason,
			Before: audit.Fields{"year": year, "revision": revision, "status": "draft"},
			After:  audit.Fields{"year": year, "revision": revision, "status": "published", "contingency_bps": 1000}}, err
	})
}

// Revision creates one complete draft from the latest published full-year
// snapshot. The original is never edited and the copied values are audited.
func Revision(ctx context.Context, db *sql.DB, year int, reason string) (int, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || len(reason) > 500 || !utf8.ValidString(reason) {
		return 0, ErrReason
	}
	var revision int
	err := audit.Changes(ctx, db, func(tx audit.Tx) ([]audit.Event, error) {
		var source int64
		if err := tx.QueryRowContext(ctx, `SELECT id, revision FROM budget_versions
			WHERE year=? AND status='published' ORDER BY revision DESC LIMIT 1`, year).Scan(&source, &revision); err != nil {
			return nil, err
		}
		var drafts int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM budget_versions WHERE year=? AND status='draft'", year).Scan(&drafts); err != nil {
			return nil, err
		}
		if drafts != 0 {
			return nil, ErrDraft
		}
		revision++
		var id int64
		if err := tx.QueryRowContext(ctx, `INSERT INTO budget_versions(year,revision,reason)
			VALUES(?,?,?) RETURNING id`, year, revision, reason).Scan(&id); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO budget_amounts(version_id,category_id,month,cents)
			SELECT ?,category_id,month,cents FROM budget_amounts WHERE version_id=?`, id, source); err != nil {
			return nil, err
		}
		var events []audit.Event
		events = append(events, audit.Event{EntityType: "budget_versions", EntityID: strconv.FormatInt(id, 10),
			Action: "create", Reason: reason, After: audit.Fields{"year": year, "revision": revision, "status": "draft"}})
		rows, err := tx.QueryContext(ctx, "SELECT category_id,month,cents FROM budget_amounts WHERE version_id=? ORDER BY category_id,month", id)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var category int64
			var month int
			var cents finance.Cents
			if err := rows.Scan(&category, &month, &cents); err != nil {
				return nil, err
			}
			events = append(events, audit.Event{EntityType: "budget_amounts", EntityID: fmt.Sprintf("%d:%d:%d", id, category, month),
				Action: "create", After: audit.Fields{"version_id": id, "category_id": category, "month": month, "cents": cents}})
		}
		return events, rows.Err()
	})
	return revision, err
}

// Discard removes only a draft and its snapshot, recording each removal.
func Discard(ctx context.Context, db *sql.DB, year, revision int) error {
	return audit.Changes(ctx, db, func(tx audit.Tx) ([]audit.Event, error) {
		var id int64
		var reason string
		err := tx.QueryRowContext(ctx, `SELECT id,reason FROM budget_versions
			WHERE year=? AND revision=? AND status='draft'`, year, revision).Scan(&id, &reason)
		if err != nil {
			return nil, err
		}
		rows, err := tx.QueryContext(ctx, `DELETE FROM budget_amounts WHERE version_id=? RETURNING category_id,month,cents`, id)
		if err != nil {
			return nil, err
		}
		var events []audit.Event
		for rows.Next() {
			var category int64
			var month int
			var cents finance.Cents
			if err := rows.Scan(&category, &month, &cents); err != nil {
				rows.Close()
				return nil, err
			}
			events = append(events, audit.Event{EntityType: "budget_amounts", EntityID: fmt.Sprintf("%d:%d:%d", id, category, month),
				Action: "delete", Reason: "Draft discarded", Before: audit.Fields{"version_id": id, "category_id": category, "month": month, "cents": cents}})
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
		if _, err := tx.ExecContext(ctx, "DELETE FROM budget_versions WHERE id=? AND status='draft'", id); err != nil {
			return nil, err
		}
		events = append(events, audit.Event{EntityType: "budget_versions", EntityID: strconv.FormatInt(id, 10),
			Action: "discard", Reason: reason, Before: audit.Fields{"year": year, "revision": revision, "status": "draft"}})
		return events, nil
	})
}

// Versions returns the published snapshots and any open draft, newest first.
func Versions(ctx context.Context, db *sql.DB, year int) ([]VersionInfo, error) {
	rows, err := db.QueryContext(ctx, `SELECT revision,reason,status='published'
		FROM budget_versions WHERE year=? ORDER BY revision DESC`, year)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var versions []VersionInfo
	for rows.Next() {
		var item VersionInfo
		item.Year = year
		if err := rows.Scan(&item.Revision, &item.Reason, &item.Published); err != nil {
			return nil, err
		}
		versions = append(versions, item)
	}
	return versions, rows.Err()
}

type VersionInfo struct {
	Year, Revision int
	Reason         string
	Published      bool
}
