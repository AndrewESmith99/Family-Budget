// Package categories maintains the shared income and expense hierarchy.
package categories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/AndrewESmith99/Family-Budget/internal/audit"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

type ValidationError string

func (e ValidationError) Error() string { return string(e) }

const (
	ErrStarter   ValidationError = "The workbook list is available only when there are no categories."
	ErrMissing   ValidationError = "Select an existing, active category."
	ErrDuplicate ValidationError = "That name is already in use at this level, including archived categories."
	ErrKind      ValidationError = "An income or expense branch must have a single type."
	ErrCycle     ValidationError = "A category cannot be its own parent or sit under one of its descendants."
	ErrHistory   ValidationError = "This change would reclassify existing amounts. Use a separate category."
	ErrParent    ValidationError = "Move or archive active subcategories first."
	ErrLeaf      ValidationError = "Only active categories without subcategories can receive new amounts."
)

type Category struct {
	ID, ParentID int64 // ParentID zero denotes the top level.
	Name         string
	Kind         finance.Kind
	Order        int
	ArchivedAt   string
	Path         string
	Leaf         bool
	Used         bool // The category itself has budget or Actual records.
}

type reader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// List returns parents before their children. Include archived categories
// and deleted manual entries when deciding which structures have history.
func List(ctx context.Context, db reader) ([]Category, error) {
	rows, err := db.QueryContext(ctx, `SELECT id,coalesce(parent_id,0),name,kind,display_order,
		coalesce(archived_at,''), id IN (
			SELECT category_id FROM budget_amounts
			UNION ALL SELECT category_id FROM manual_actuals
			UNION ALL SELECT category_id FROM historical_actuals
			UNION ALL SELECT category_id FROM historical_variations
			UNION ALL SELECT category_id FROM actual_source
		) FROM categories ORDER BY kind DESC, display_order, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	children := make(map[int64][]Category)
	count := 0
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.ParentID, &c.Name, &c.Kind, &c.Order, &c.ArchivedAt, &c.Used); err != nil {
			return nil, err
		}
		if c.ID <= 0 {
			return nil, errors.New("invalid category identifier")
		}
		children[c.ParentID] = append(children[c.ParentID], c)
		count++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var ordered []Category
	var visit func(Category) error
	visit = func(parent Category) error {
		for _, c := range children[parent.ID] {
			c.Path = c.Name
			if parent.ID != 0 {
				if parent.Kind != c.Kind {
					return ErrKind
				}
				c.Path = parent.Path + " / " + c.Name
			}
			c.Leaf = len(children[c.ID]) == 0
			ordered = append(ordered, c)
			if err := visit(c); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(Category{}); err != nil {
		return nil, err
	}
	if len(ordered) != count {
		return nil, ErrCycle
	}
	return ordered, nil
}

func (c Category) CheckLeaf() error {
	if c.ID <= 0 || !c.Leaf || c.ArchivedAt != "" {
		return ErrLeaf
	}
	return nil
}

// Rollup calculates ancestor totals from a single set of leaf values. A
// historical report may include archived leaves. Missing cells stay absent.
// Use the parent-first order returned by List.
func Rollup(list []Category, amounts map[int64]finance.Cents) (map[int64]finance.Cents, error) {
	totals := make(map[int64]finance.Cents, len(list))
	for _, item := range list {
		if value, supplied := amounts[item.ID]; supplied {
			if !item.Leaf {
				return nil, ErrLeaf
			}
			totals[item.ID] = value
		}
	}
	if len(totals) != len(amounts) {
		return nil, ErrMissing
	}
	for i := len(list) - 1; i >= 0; i-- {
		item := list[i]
		value, present := totals[item.ID]
		if !present || item.ParentID == 0 {
			continue
		}
		sum, err := finance.Sum(totals[item.ParentID], value)
		if err != nil {
			return nil, err
		}
		totals[item.ParentID] = sum
	}
	return totals, nil
}

func (c Category) fields() audit.Fields {
	var parent, archived any
	if c.ParentID != 0 {
		parent = c.ParentID
	}
	if c.ArchivedAt != "" {
		archived = c.ArchivedAt
	}
	return audit.Fields{"name": c.Name, "kind": string(c.Kind), "parent_id": parent, "display_order": c.Order, "archived_at": archived}
}

func (c Category) event(action string, before audit.Fields) audit.Event {
	return audit.Event{Action: action, EntityType: "categories", EntityID: strconv.FormatInt(c.ID, 10), Before: before, After: c.fields()}
}

func insert(ctx context.Context, tx audit.Tx, c Category) (audit.Event, error) {
	err := tx.QueryRowContext(ctx, `INSERT INTO categories(parent_id,kind,name,display_order)
		VALUES(NULLIF(?,0),?,?,?) RETURNING id`, c.ParentID, c.Kind, c.Name, c.Order).Scan(&c.ID)
	return c.event("create", nil), err
}

// Save creates a category when ID is zero and edits an existing one otherwise.
func Save(ctx context.Context, db *sql.DB, input Category) error {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || !utf8.ValidString(input.Name) || strings.IndexFunc(input.Name, unicode.IsControl) >= 0 {
		return ValidationError("Enter a category name without control characters.")
	}
	if input.Kind != finance.Income && input.Kind != finance.Expense {
		return ErrKind
	}
	if input.Order < 0 {
		return ValidationError("Display order must be zero or greater.")
	}
	return audit.Change(ctx, db, func(tx audit.Tx) (audit.Event, error) {
		list, err := List(ctx, tx)
		if err != nil {
			return audit.Event{}, err
		}
		old, err := validate(list, input)
		if err != nil {
			return audit.Event{}, err
		}
		if input.ID == 0 {
			input.ArchivedAt = ""
			return insert(ctx, tx, input)
		}
		input.ArchivedAt = old.ArchivedAt
		return update(ctx, tx, old, input, "edit")
	})
}

func validate(list []Category, c Category) (Category, error) {
	byID := make(map[int64]Category, len(list))
	for _, item := range list {
		byID[item.ID] = item
		if item.ID != c.ID && item.ParentID == c.ParentID && item.Kind == c.Kind && strings.EqualFold(item.Name, c.Name) {
			return Category{}, ErrDuplicate
		}
	}
	old := byID[c.ID]
	if c.ID != 0 && (old.ID == 0 || old.ArchivedAt != "") {
		return Category{}, ErrMissing
	}
	if c.ParentID != 0 {
		parent := byID[c.ParentID]
		if parent.ID == 0 || parent.ArchivedAt != "" {
			return Category{}, ErrMissing
		}
		if parent.Kind != c.Kind {
			return Category{}, ErrKind
		}
		if parent.Used {
			return Category{}, ErrHistory
		}
		for id := c.ParentID; id != 0; id = byID[id].ParentID {
			if id == c.ID {
				return Category{}, ErrCycle
			}
		}
	}
	if c.ID != 0 && (c.ParentID != old.ParentID || c.Kind != old.Kind) {
		// Moving a branch would also move every posted descendant.
		for _, item := range list {
			if !item.Used {
				continue
			}
			for id := item.ID; id != 0; id = byID[id].ParentID {
				if id == c.ID {
					return Category{}, ErrHistory
				}
			}
		}
		if !old.Leaf && old.Kind != c.Kind {
			return Category{}, ErrKind
		}
	}
	return old, nil
}

func Archive(ctx context.Context, db *sql.DB, id int64) error {
	return audit.Changes(ctx, db, func(tx audit.Tx) ([]audit.Event, error) {
		list, err := List(ctx, tx)
		if err != nil {
			return nil, err
		}
		var old Category
		for _, c := range list {
			if c.ID == id {
				old = c
			}
			if c.ParentID == id && c.ArchivedAt == "" {
				return nil, ErrParent
			}
		}
		if old.ID == 0 || old.ArchivedAt != "" {
			return nil, ErrMissing
		}
		events, err := clearDraftZeros(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		archived := old
		archived.ArchivedAt = time.Now().UTC().Format(time.RFC3339)
		event, err := update(ctx, tx, old, archived, "archive")
		return append(events, event), err
	})
}

// Check all drafts before removing any rows. Published snapshots are excluded
// from both the check and the deletion, even when the amount is zero.
func clearDraftZeros(ctx context.Context, tx audit.Tx, id int64) ([]audit.Event, error) {
	var year int
	err := tx.QueryRowContext(ctx, `SELECT v.year FROM budget_amounts a
		JOIN budget_versions v ON v.id=a.version_id
		WHERE a.category_id=? AND v.status='draft' AND a.cents<>0 ORDER BY v.year LIMIT 1`, id).Scan(&year)
	if err == nil {
		return nil, ValidationError(fmt.Sprintf("Set this category’s amounts to zero in the %d draft and save it before archiving.", year))
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `DELETE FROM budget_amounts WHERE category_id=? AND cents=0
		AND version_id IN (SELECT id FROM budget_versions WHERE status='draft')
		RETURNING version_id,month`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []audit.Event
	for rows.Next() {
		var version int64
		var month int
		if err := rows.Scan(&version, &month); err != nil {
			return nil, err
		}
		events = append(events, audit.Event{
			EntityType: "budget_amounts", EntityID: fmt.Sprintf("%d:%d:%d", version, id, month),
			Action: "delete", Reason: "Category archived",
			Before: audit.Fields{"version_id": version, "category_id": id, "month": month, "cents": 0},
		})
	}
	return events, rows.Err()
}

func update(ctx context.Context, tx audit.Tx, old, c Category, action string) (audit.Event, error) {
	err := tx.QueryRowContext(ctx, `UPDATE categories SET parent_id=NULLIF(?,0),kind=?,name=?,
		display_order=?,archived_at=NULLIF(?,'') WHERE id=? AND archived_at IS NULL RETURNING id`,
		c.ParentID, c.Kind, c.Name, c.Order, c.ArchivedAt, c.ID).Scan(&c.ID)
	return c.event(action, old.fields()), err
}
