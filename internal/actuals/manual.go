package actuals

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/AndrewESmith99/Family-Budget/internal/audit"
	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

var (
	ErrEntry      = errors.New("select an active leaf category and enter a valid Actual")
	ErrHistorical = errors.New("this month uses historical Actuals")
	ErrReason     = errors.New("provide a reason for this change")
)

type SourcePreview struct {
	Historical, Manual finance.Cents
}

type Entry struct {
	ID                                    int64
	Date                                  string
	CategoryID                            int64
	Cents                                 finance.Cents
	Description, DeletedAt, DeletedReason string
}
type Cell struct {
	Year, Month int
	CategoryID  int64
}

func checkCell(ctx context.Context, tx audit.Tx, c Cell) error {
	if !finance.ValidYear(c.Year) || c.Month < 1 || c.Month > 12 || c.CategoryID < 1 {
		return ErrEntry
	}
	var mode string
	err := tx.QueryRowContext(ctx, "SELECT mode FROM actual_source WHERE year=? AND month=? AND category_id=?", c.Year, c.Month, c.CategoryID).Scan(&mode)
	if err == nil && mode == "historical" {
		return ErrHistorical
	}
	return checkLeaf(ctx, tx, c)
}

func checkLeaf(ctx context.Context, tx audit.Tx, c Cell) error {
	if !finance.ValidYear(c.Year) || c.Month < 1 || c.Month > 12 || c.CategoryID < 1 {
		return ErrEntry
	}
	list, err := categories.List(ctx, tx)
	if err != nil {
		return err
	}
	for _, item := range list {
		if item.ID == c.CategoryID && item.CheckLeaf() == nil {
			return nil
		}
	}
	return ErrEntry
}
func fields(e Entry) audit.Fields {
	return audit.Fields{"entry_date": e.Date, "category_id": e.CategoryID, "cents": e.Cents, "description": e.Description, "deleted_at": nil}
}
func Create(ctx context.Context, db *sql.DB, c Cell, date string, cents finance.Cents, description, reason string) (int64, error) {
	day, err := finance.ParseDate(date)
	if err != nil || day.Year() != c.Year || int(day.Month()) != c.Month || strings.TrimSpace(description) == "" || len(description) > 500 || finance.ValidateManualActual(cents, reason) != nil {
		return 0, ErrEntry
	}
	var id int64
	err = audit.Change(ctx, db, func(tx audit.Tx) (audit.Event, error) {
		if err := checkCell(ctx, tx, c); err != nil {
			return audit.Event{}, err
		}
		err := tx.QueryRowContext(ctx, "INSERT INTO manual_actuals(entry_date,category_id,cents,description) VALUES(?,?,?,?) RETURNING id", day.Format(time.DateOnly), c.CategoryID, cents, strings.TrimSpace(description)).Scan(&id)
		return audit.Event{EntityType: "manual_actuals", EntityID: strconv.FormatInt(id, 10), Action: "create", Reason: strings.TrimSpace(reason), After: fields(Entry{Date: day.Format(time.DateOnly), CategoryID: c.CategoryID, Cents: cents, Description: strings.TrimSpace(description)})}, err
	})
	return id, err
}
func Edit(ctx context.Context, db *sql.DB, id int64, date string, cents finance.Cents, description, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return ErrReason
	}
	day, err := finance.ParseDate(date)
	if err != nil || strings.TrimSpace(description) == "" || len(description) > 500 || finance.ValidateManualActual(cents, reason) != nil {
		return ErrEntry
	}
	return audit.Change(ctx, db, func(tx audit.Tx) (audit.Event, error) {
		var old Entry
		var year, month int
		err := tx.QueryRowContext(ctx, "SELECT id,entry_date,category_id,cents,description,coalesce(deleted_at,''),year,month FROM manual_actuals WHERE id=?", id).Scan(&old.ID, &old.Date, &old.CategoryID, &old.Cents, &old.Description, &old.DeletedAt, &year, &month)
		if err != nil {
			return audit.Event{}, err
		}
		if old.DeletedAt != "" || day.Year() != year || int(day.Month()) != month {
			return audit.Event{}, ErrEntry
		}
		if err := checkCell(ctx, tx, Cell{year, month, old.CategoryID}); err != nil {
			return audit.Event{}, err
		}
		next := Entry{ID: id, Date: day.Format(time.DateOnly), CategoryID: old.CategoryID, Cents: cents, Description: strings.TrimSpace(description)}
		_, err = tx.ExecContext(ctx, "UPDATE manual_actuals SET entry_date=?,cents=?,description=? WHERE id=? AND deleted_at IS NULL", next.Date, next.Cents, next.Description, id)
		return audit.Event{EntityType: "manual_actuals", EntityID: strconv.FormatInt(id, 10), Action: "edit", Before: fields(old), After: fields(next), Reason: strings.TrimSpace(reason)}, err
	})
}
func Delete(ctx context.Context, db *sql.DB, id int64, reason string) error {
	return setDeleted(ctx, db, id, reason, false)
}
func Restore(ctx context.Context, db *sql.DB, id int64, reason string) error {
	return setDeleted(ctx, db, id, reason, true)
}
func setDeleted(ctx context.Context, db *sql.DB, id int64, reason string, restore bool) error {
	if strings.TrimSpace(reason) == "" {
		return ErrReason
	}
	return audit.Change(ctx, db, func(tx audit.Tx) (audit.Event, error) {
		var e Entry
		err := tx.QueryRowContext(ctx, "SELECT id,entry_date,category_id,cents,description,coalesce(deleted_at,''),coalesce(deleted_reason,'') FROM manual_actuals WHERE id=?", id).Scan(&e.ID, &e.Date, &e.CategoryID, &e.Cents, &e.Description, &e.DeletedAt, &e.DeletedReason)
		if err != nil {
			return audit.Event{}, err
		}
		action := "delete"
		var deleted any
		var deletedReason any
		if restore {
			if e.DeletedAt == "" {
				return audit.Event{}, ErrEntry
			}
			action = "restore"
		} else {
			if e.DeletedAt != "" {
				return audit.Event{}, ErrEntry
			}
			deleted = time.Now().UTC().Format(time.RFC3339)
			deletedReason = strings.TrimSpace(reason)
		}
		before := fields(e)
		condition := "deleted_at IS NULL"
		if restore {
			condition = "deleted_at IS NOT NULL"
		}
		_, err = tx.ExecContext(ctx, "UPDATE manual_actuals SET deleted_at=?,deleted_reason=? WHERE id=? AND "+condition, deleted, deletedReason, id)
		after := fields(e)
		after["deleted_at"] = deleted
		after["deleted_reason"] = deletedReason
		return audit.Event{EntityType: "manual_actuals", EntityID: strconv.FormatInt(id, 10), Action: action, Reason: strings.TrimSpace(reason), Before: before, After: after}, err
	})
}

func Entries(ctx context.Context, db *sql.DB, cell Cell) ([]Entry, error) {
	if !finance.ValidYear(cell.Year) || cell.Month < 1 || cell.Month > 12 || cell.CategoryID < 1 {
		return nil, ErrEntry
	}
	rows, err := db.QueryContext(ctx, `SELECT id,entry_date,category_id,cents,description,coalesce(deleted_at,''),coalesce(deleted_reason,'')
		FROM manual_actuals WHERE year=? AND month=? AND category_id=? ORDER BY entry_date,id`, cell.Year, cell.Month, cell.CategoryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []Entry
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.Date, &e.CategoryID, &e.Cents, &e.Description, &e.DeletedAt, &e.DeletedReason); err != nil {
			return nil, err
		}
		items = append(items, e)
	}
	return items, rows.Err()
}
func Total(ctx context.Context, db *sql.DB, cell Cell) (finance.Cents, error) {
	var cents finance.Cents
	err := db.QueryRowContext(ctx, "SELECT cents FROM monthly_actual WHERE year=? AND month=? AND category_id=?", cell.Year, cell.Month, cell.CategoryID).Scan(&cents)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return cents, err
}

// PreviewManualSwitch returns the historical amount that would be replaced
// and the existing manual amount that would become authoritative.
func PreviewManualSwitch(ctx context.Context, db *sql.DB, cell Cell) (SourcePreview, error) {
	if !finance.ValidYear(cell.Year) || cell.Month < 1 || cell.Month > 12 || cell.CategoryID < 1 {
		return SourcePreview{}, ErrEntry
	}
	var preview SourcePreview
	var mode string
	var historicalExists bool
	err := db.QueryRowContext(ctx, `SELECT coalesce((SELECT cents FROM historical_actuals
		WHERE year=? AND month=? AND category_id=?),0),
		coalesce((SELECT sum(cents) FROM manual_actuals WHERE year=? AND month=? AND category_id=? AND deleted_at IS NULL),0),
		coalesce((SELECT mode FROM actual_source WHERE year=? AND month=? AND category_id=?),''),
		EXISTS(SELECT 1 FROM historical_actuals WHERE year=? AND month=? AND category_id=?)`,
		cell.Year, cell.Month, cell.CategoryID, cell.Year, cell.Month, cell.CategoryID,
		cell.Year, cell.Month, cell.CategoryID, cell.Year, cell.Month, cell.CategoryID).Scan(&preview.Historical, &preview.Manual, &mode, &historicalExists)
	if err != nil {
		return SourcePreview{}, err
	}
	if mode != "historical" || !historicalExists {
		return SourcePreview{}, ErrHistorical
	}
	return preview, nil
}

// SwitchToManual requires the exact totals the user previewed. The atomic
// update retains imported evidence and activates any manual entries already
// present for that cell.
func SwitchToManual(ctx context.Context, db *sql.DB, cell Cell, expected SourcePreview, reason string) error {
	if strings.TrimSpace(reason) == "" || len(strings.TrimSpace(reason)) > 500 {
		return ErrReason
	}
	return audit.Change(ctx, db, func(tx audit.Tx) (audit.Event, error) {
		if err := checkLeaf(ctx, tx, cell); err != nil {
			return audit.Event{}, err
		}
		var current SourcePreview
		var mode string
		var historicalExists bool
		err := tx.QueryRowContext(ctx, `SELECT coalesce((SELECT cents FROM historical_actuals
			WHERE year=? AND month=? AND category_id=?),0),
			coalesce((SELECT sum(cents) FROM manual_actuals WHERE year=? AND month=? AND category_id=? AND deleted_at IS NULL),0),
			coalesce((SELECT mode FROM actual_source WHERE year=? AND month=? AND category_id=?),''),
			EXISTS(SELECT 1 FROM historical_actuals WHERE year=? AND month=? AND category_id=?)`,
			cell.Year, cell.Month, cell.CategoryID, cell.Year, cell.Month, cell.CategoryID,
			cell.Year, cell.Month, cell.CategoryID, cell.Year, cell.Month, cell.CategoryID).Scan(&current.Historical, &current.Manual, &mode, &historicalExists)
		if err != nil {
			return audit.Event{}, err
		}
		if mode != "historical" || !historicalExists || current != expected {
			return audit.Event{}, ErrHistorical
		}
		result, err := tx.ExecContext(ctx, `UPDATE actual_source SET mode='manual'
			WHERE year=? AND month=? AND category_id=? AND mode='historical'`, cell.Year, cell.Month, cell.CategoryID)
		if err != nil {
			return audit.Event{}, err
		}
		changed, err := result.RowsAffected()
		if err != nil || changed != 1 {
			if err != nil {
				return audit.Event{}, err
			}
			return audit.Event{}, ErrHistorical
		}
		return audit.Event{EntityType: "actual_source", EntityID: strconv.Itoa(cell.Year) + ":" + strconv.Itoa(cell.Month) + ":" + strconv.FormatInt(cell.CategoryID, 10),
			Action: "switch_to_manual", Reason: strings.TrimSpace(reason),
			Before: audit.Fields{"year": cell.Year, "month": cell.Month, "category_id": cell.CategoryID, "mode": "historical", "cents": current.Historical},
			After:  audit.Fields{"year": cell.Year, "month": cell.Month, "category_id": cell.CategoryID, "mode": "manual", "cents": current.Manual}}, nil
	})
}
