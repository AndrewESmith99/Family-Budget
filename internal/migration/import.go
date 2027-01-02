package migration

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/AndrewESmith99/Family-Budget/internal/audit"
	"github.com/AndrewESmith99/Family-Budget/internal/categories"
)

var (
	ErrImport    = errors.New("workbook preview must be complete and resolved before import")
	ErrDuplicate = errors.New("this workbook has already been imported")
	ErrOverlap   = errors.New("existing budget or Actuals overlap this workbook; review the source before importing")
	ErrStorage   = errors.New("could not preserve the source workbook in protected storage")
	ErrReview    = errors.New("review the workbook exceptions before confirming import")
)

type ImportResult struct {
	RunID, BudgetVersionID                   int64
	BudgetCells, ActualCells, VariationCells int
	StoredPath                               string
}

type importReport struct {
	Filename   string  `json:"filename"`
	StoredPath string  `json:"stored_path"`
	SHA256     string  `json:"sha256"`
	Year       int     `json:"year"`
	Warnings   []Issue `json:"warnings,omitempty"`
}

// Commit stores the original workbook in the environment's protected data
// directory and imports the reviewed 2010 Budget, Actual and Variation data
// atomically with its audit trail. The explicit reviewed flag acknowledges
// non-blocking source variation and annual-total discrepancies.
func Commit(ctx context.Context, db *sql.DB, dataDir, filename string, data []byte, preview Preview, reviewed bool) (result ImportResult, err error) {
	if err := validateImport(data, preview); err != nil {
		return result, err
	}
	warnings := make([]Issue, 0, len(preview.Issues))
	for _, issue := range preview.Issues {
		if issue.Kind != "formula-error" && issue.Kind != "variation-mismatch" && issue.Kind != "annual-total" {
			return result, ErrImport
		}
		warnings = append(warnings, issue)
	}
	if len(warnings) > 0 && !reviewed {
		return result, ErrReview
	}
	filename = filepath.Base(strings.ReplaceAll(filename, "\\", "/"))
	if filename == "." || filename == "" || len(filename) > 255 {
		return result, ErrImport
	}
	storedPath, err := preserveWorkbook(dataDir, preview.SHA256, data)
	if err != nil {
		return result, err
	}
	report, err := json.Marshal(importReport{Filename: filename, StoredPath: storedPath, SHA256: preview.SHA256, Year: 2010, Warnings: warnings})
	if err != nil {
		return result, err
	}

	seen := make(map[int64]bool)
	for _, row := range preview.Rows {
		if row.CategoryID <= 0 || seen[row.CategoryID] {
			return result, ErrImport
		}
		seen[row.CategoryID] = true
	}

	err = audit.Changes(ctx, db, func(tx audit.Tx) ([]audit.Event, error) {
		activeLeaves, err := categories.List(ctx, tx)
		if err != nil {
			return nil, err
		}
		leafByID := make(map[int64]categories.Category)
		for _, category := range activeLeaves {
			if category.Leaf && category.ArchivedAt == "" {
				leafByID[category.ID] = category
			}
		}
		if len(leafByID) != len(seen) {
			return nil, ErrImport
		}
		for _, row := range preview.Rows {
			category, ok := leafByID[row.CategoryID]
			if !ok || category.Kind != row.Kind {
				return nil, ErrImport
			}
		}
		var duplicate bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM migration_runs WHERE sha256=? AND status='committed')", preview.SHA256).Scan(&duplicate); err != nil {
			return nil, err
		}
		if duplicate {
			return nil, ErrDuplicate
		}
		var overlap bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM budget_versions WHERE year=2010)
			OR EXISTS(SELECT 1 FROM historical_actuals WHERE year=2010)
			OR EXISTS(SELECT 1 FROM historical_variations WHERE year=2010)`).Scan(&overlap); err != nil {
			return nil, err
		}
		if overlap {
			return nil, ErrOverlap
		}
		var year int
		yearErr := tx.QueryRowContext(ctx, "INSERT INTO financial_years(year) VALUES(2010) ON CONFLICT(year) DO NOTHING RETURNING year").Scan(&year)
		var events []audit.Event
		if yearErr == nil {
			events = append(events, audit.Event{EntityType: "financial_years", EntityID: "2010", Action: "create", After: audit.Fields{"year": 2010}})
		} else if !errors.Is(yearErr, sql.ErrNoRows) {
			return nil, yearErr
		}
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM manual_actuals
			WHERE year=2010 AND deleted_at IS NULL AND category_id IN (`+placeholders(len(seen))+`))`, categoryIDs(seen)...).Scan(&overlap); err != nil {
			return nil, err
		}
		if overlap {
			return nil, ErrOverlap
		}
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM actual_source
			WHERE year=2010 AND mode='historical' AND category_id IN (`+placeholders(len(seen))+`))`, categoryIDs(seen)...).Scan(&overlap); err != nil {
			return nil, err
		}
		if overlap {
			return nil, ErrOverlap
		}
		if err := tx.QueryRowContext(ctx, `INSERT INTO migration_runs(filename,sha256,status,report_json)
			VALUES(?,?,'staged',?) RETURNING id`, filename, preview.SHA256, string(report)).Scan(&result.RunID); err != nil {
			return nil, err
		}
		if err := tx.QueryRowContext(ctx, `INSERT INTO budget_versions(year,revision,status,reason)
			VALUES(2010,0,'draft',?) RETURNING id`, "Imported workbook "+preview.SHA256[:12]).Scan(&result.BudgetVersionID); err != nil {
			return nil, err
		}
		for _, row := range preview.Rows {
			for month := 1; month <= 12; month++ {
				budgetCell, actualCell, variationCell := row.Budget[month-1], row.Actual[month-1], row.Variation[month-1]
				if _, err := tx.ExecContext(ctx, `INSERT INTO budget_amounts(version_id,category_id,month,cents,migration_run_id,source_cell)
					VALUES(?,?,?,?,?,?)`, result.BudgetVersionID, row.CategoryID, month, budgetCell.Cents, result.RunID, budgetCell.Address); err != nil {
					return nil, err
				}
				result.BudgetCells++
				events = append(events, audit.Event{EntityType: "budget_amounts", EntityID: fmt.Sprintf("%d:%d:%d", result.BudgetVersionID, row.CategoryID, month), Action: "create", After: audit.Fields{"version_id": result.BudgetVersionID, "category_id": row.CategoryID, "month": month, "cents": budgetCell.Cents, "migration_run_id": result.RunID, "source_cell": budgetCell.Address}})
				if _, err := tx.ExecContext(ctx, `INSERT INTO historical_actuals(year,month,category_id,cents,migration_run_id,source_sheet,source_cell)
					VALUES(2010,?,?,?,?,?,?)`, month, row.CategoryID, actualCell.Cents, result.RunID, actualCell.Sheet, actualCell.Address); err != nil {
					return nil, err
				}
				result.ActualCells++
				var priorMode string
				modeErr := tx.QueryRowContext(ctx, "SELECT mode FROM actual_source WHERE year=2010 AND month=? AND category_id=?", month, row.CategoryID).Scan(&priorMode)
				if modeErr != nil && !errors.Is(modeErr, sql.ErrNoRows) {
					return nil, modeErr
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO actual_source(year,month,category_id,mode)
					VALUES(2010,?,?,'historical') ON CONFLICT(year,month,category_id) DO UPDATE SET mode='historical'`, month, row.CategoryID); err != nil {
					return nil, err
				}
				if variationCell.Present && variationCell.Invalid == "" {
					if _, err := tx.ExecContext(ctx, `INSERT INTO historical_variations(year,month,category_id,cents,migration_run_id,source_sheet,source_cell)
						VALUES(2010,?,?,?,?,?,?)`, month, row.CategoryID, variationCell.Cents, result.RunID, variationCell.Sheet, variationCell.Address); err != nil {
						return nil, err
					}
					result.VariationCells++
				}
				sourceEvent := audit.Event{EntityType: "actual_source", EntityID: fmt.Sprintf("2010:%d:%d", month, row.CategoryID), Action: "select_historical", After: audit.Fields{"year": 2010, "month": month, "category_id": row.CategoryID, "mode": "historical", "migration_run_id": result.RunID}}
				if priorMode != "" {
					sourceEvent.Before = audit.Fields{"year": 2010, "month": month, "category_id": row.CategoryID, "mode": priorMode}
				}
				events = append(events,
					audit.Event{EntityType: "historical_actuals", EntityID: fmt.Sprintf("2010:%d:%d", month, row.CategoryID), Action: "create", After: audit.Fields{"year": 2010, "month": month, "category_id": row.CategoryID, "cents": actualCell.Cents, "migration_run_id": result.RunID, "source_sheet": actualCell.Sheet, "source_cell": actualCell.Address}},
					sourceEvent,
				)
				if variationCell.Present && variationCell.Invalid == "" {
					events = append(events, audit.Event{EntityType: "historical_variations", EntityID: fmt.Sprintf("2010:%d:%d", month, row.CategoryID), Action: "create", After: audit.Fields{"year": 2010, "month": month, "category_id": row.CategoryID, "cents": variationCell.Cents, "migration_run_id": result.RunID, "source_sheet": variationCell.Sheet, "source_cell": variationCell.Address}})
				}
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE budget_versions SET status='published' WHERE id=?", result.BudgetVersionID); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE migration_runs SET status='committed' WHERE id=?", result.RunID); err != nil {
			return nil, err
		}
		events = append(events,
			audit.Event{EntityType: "budget_versions", EntityID: strconv.FormatInt(result.BudgetVersionID, 10), Action: "publish", Reason: "Imported and reviewed workbook " + preview.SHA256[:12], After: audit.Fields{"year": 2010, "revision": 0, "status": "published", "contingency_bps": 1000}},
			audit.Event{EntityType: "migration_runs", EntityID: strconv.FormatInt(result.RunID, 10), Action: "commit", After: audit.Fields{"status": "committed", "sha256": preview.SHA256, "filename": filename, "stored_path": storedPath}},
		)
		return events, nil
	})
	if err != nil {
		return ImportResult{}, err
	}
	result.StoredPath = storedPath
	return result, nil
}

func validateImport(data []byte, preview Preview) error {
	if len(data) == 0 || len(data) > MaxWorkbookBytes || preview.SHA256 == "" || preview.SHA256 != sha256Hex(data) || len(preview.Rows) == 0 {
		return ErrImport
	}
	if preview.Unmapped != 0 || preview.Duplicates != 0 {
		return ErrImport
	}
	for _, row := range preview.Rows {
		if row.CategoryID <= 0 {
			return ErrImport
		}
		for month := 0; month < 12; month++ {
			for _, cell := range []Cell{row.Budget[month], row.Actual[month]} {
				if !cell.Present || cell.Invalid != "" || (cell.Sheet == "Budget 10" && cell.Cents < 0) {
					return ErrImport
				}
			}
		}
	}
	return nil
}

func preserveWorkbook(dataDir, digest string, data []byte) (string, error) {
	if !filepath.IsAbs(dataDir) || filepath.Clean(dataDir) != dataDir || len(digest) != 64 {
		return "", ErrStorage
	}
	root, err := os.Lstat(dataDir)
	resolved, resolveErr := filepath.EvalSymlinks(dataDir)
	if err != nil || resolveErr != nil || !root.IsDir() || resolved != dataDir {
		return "", ErrStorage
	}
	dir := filepath.Join(dataDir, "migration-sources")
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", ErrStorage
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", ErrStorage
	}
	path := filepath.Join(dir, digest+".xlsx")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		info, statErr := os.Lstat(path)
		if statErr != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return "", ErrStorage
		}
		existing, readErr := os.ReadFile(path)
		if readErr != nil || sha256Hex(existing) != digest {
			return "", ErrStorage
		}
		return path, nil
	}
	if err != nil {
		return "", ErrStorage
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		os.Remove(path)
		return "", ErrStorage
	}
	if err := file.Sync(); err != nil {
		file.Close()
		os.Remove(path)
		return "", ErrStorage
	}
	if err := file.Close(); err != nil {
		os.Remove(path)
		return "", ErrStorage
	}
	return path, nil
}

func placeholders(count int) string {
	if count == 0 {
		return "NULL"
	}
	return strings.TrimRight(strings.Repeat("?,", count), ",")
}

func categoryIDs(seen map[int64]bool) []any {
	ids := make([]any, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	return ids
}
