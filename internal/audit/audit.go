// Package audit commits a material change and its history in one transaction.
package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/AndrewESmith99/Family-Budget/internal/finance"
)

// Tx exposes queries and writes. Change owns commit and rollback.
type Tx interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Event identifies one logical change. Use stable identifiers, never credentials.
// A nil snapshot or an absent reason is stored as SQL NULL.
type Event struct {
	Action, EntityType, EntityID string
	Before, After                Fields
	Reason                       string
}

// Fields contains only explicitly selected values from the affected record.
type Fields map[string]any

var ErrInvalidEvent = errors.New("invalid or unsafe audit event")

// Change lets the callback include generated IDs and values read inside the
// transaction. Callback errors pass through unchanged. The caller must use
// the supplied Tx for all reads and writes in the callback.
func Change(ctx context.Context, db *sql.DB, change func(Tx) (Event, error)) error {
	return Changes(ctx, db, func(tx Tx) ([]Event, error) {
		event, err := change(tx)
		return []Event{event}, err
	})
}

// Changes commits related writes together, with one audit event per entity.
func Changes(ctx context.Context, db *sql.DB, change func(Tx) ([]Event, error)) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	events, err := change(tx)
	if err != nil {
		return err
	}
	if len(events) == 0 {
		return ErrInvalidEvent
	}
	for _, event := range events {
		if err := event.append(ctx, tx); err != nil {
			return fmt.Errorf("record audit event: %w", err)
		}
	}
	return tx.Commit()
}

func (e Event) validate() error {
	if strings.TrimSpace(e.Action) == "" || strings.TrimSpace(e.EntityID) == "" ||
		!utf8.ValidString(e.Action) || !utf8.ValidString(e.EntityID) || !utf8.ValidString(e.Reason) {
		return ErrInvalidEvent
	}
	switch e.EntityType {
	case "app_user":
		// Reject any extra payload on account events.
		switch e.Action {
		case "admin_created", "login", "logout", "password_changed":
		default:
			return ErrInvalidEvent
		}
		if e.EntityID != "1" || e.Before != nil || e.After != nil || e.Reason != "" {
			return ErrInvalidEvent
		}
		return nil
	case "manual_actuals":
		switch e.Action {
		case "create":
			if e.Before != nil {
				return ErrInvalidEvent
			}
		case "edit", "delete", "restore":
			if e.Before == nil || e.After == nil || strings.TrimSpace(e.Reason) == "" {
				return ErrInvalidEvent
			}
		default:
			return ErrInvalidEvent
		}
	case "budget_versions":
		if e.Action == "publish" || e.After["status"] == "published" {
			if e.After["status"] != "published" || strings.TrimSpace(e.Reason) == "" {
				return ErrInvalidEvent
			}
		}
	case "financial_years", "categories", "budget_amounts", "actual_source", "migration_runs", "historical_actuals", "historical_variations":
		// These changes use the common snapshot checks below.
	default:
		return ErrInvalidEvent
	}
	if e.Before == nil && e.After == nil {
		return ErrInvalidEvent
	}
	return nil
}

func (e Event) append(ctx context.Context, tx Tx) error {
	if err := e.validate(); err != nil {
		return err
	}
	before, err := e.Before.encode()
	if err != nil {
		return err
	}
	after, err := e.After.encode()
	if err != nil {
		return err
	}
	// Migration 001 fixes the sole administrator's ID at 1 and supplies UTC time.
	result, err := tx.ExecContext(ctx, `INSERT INTO audit_events
		(user_id, action, entity_type, entity_id, before_json, after_json, reason)
		VALUES (1, ?, ?, ?, ?, ?, NULLIF(?, ''))`,
		e.Action, e.EntityType, e.EntityID, before, after, strings.TrimSpace(e.Reason))
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("expected one audit row")
	}
	return nil
}

// Reject unknown fields and nested payloads. Validation errors deliberately
// omit submitted data.
func (f Fields) encode() (any, error) {
	if f == nil {
		return nil, nil
	}
	if len(f) == 0 {
		return nil, ErrInvalidEvent
	}
	for key, value := range f {
		switch key {
		case "year", "month", "parent_id", "category_id", "display_order", "revision",
			"version_id", "migration_run_id", "contingency_bps", "cents":
			switch value.(type) {
			case int, int64, finance.Cents, nil:
			default:
				return nil, ErrInvalidEvent
			}
		case "name", "kind", "status", "mode", "entry_date", "description", "archived_at", "deleted_at", "deleted_reason", "filename", "sha256", "source_sheet", "source_cell", "stored_path":
			if text, ok := value.(string); value != nil && (!ok || !utf8.ValidString(text)) {
				return nil, ErrInvalidEvent
			}
		default:
			return nil, ErrInvalidEvent
		}
	}
	data, err := json.Marshal(f)
	if err != nil {
		return nil, err
	}
	return string(data), nil
}
