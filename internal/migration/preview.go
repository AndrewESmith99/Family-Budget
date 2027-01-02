// Package migration inspects Stage 1 Excel workbooks without importing data.
package migration

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
	"github.com/xuri/excelize/v2"
)

const (
	MaxWorkbookBytes = 20 << 20
	maxExpandedBytes = 64 << 20
	maxZipEntries    = 256
	maxSheetRows     = 256
)

var ErrWorkbook = errors.New("upload a supported Stage 1 .xlsx workbook")

type Cell struct {
	Sheet, Address, Raw, Formula, Invalid string
	Cents                                 finance.Cents
	Present                               bool
}

type CategoryRow struct {
	ExcelRow     int
	Name         string
	Kind         finance.Kind
	CategoryID   int64
	CategoryName string
	Budget       [12]Cell
	Actual       [12]Cell
	Variation    [12]Cell
}

type Issue struct {
	Kind, Sheet, Cell, Message string
}

type Preview struct {
	SHA256        string
	Worksheets    []string
	Rows          []CategoryRow
	Issues        []Issue
	InputCells    int
	Missing       int
	FormulaErrors int
	Mismatches    int
	Duplicates    int
	Unmapped      int
}

// Analyze validates and previews the known BudgetForAndrew workbook structure.
// It never writes the workbook or database. categoryMap may override exact-name
// matches for the workbook's Excel row numbers.
func Analyze(data []byte, appCategories []categories.Category, categoryMap map[int]int64) (result Preview, err error) {
	if len(data) == 0 || len(data) > MaxWorkbookBytes {
		return result, ErrWorkbook
	}
	if err := preflight(data); err != nil {
		return result, err
	}
	// Convert parser panics from malformed input into an ordinary preview error.
	defer func() {
		if recover() != nil {
			result = Preview{}
			err = ErrWorkbook
		}
	}()
	f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: maxExpandedBytes})
	if err != nil {
		return result, ErrWorkbook
	}
	defer f.Close()
	result.Worksheets = f.GetSheetList()
	for _, required := range []string{"Budget 10", "Actual 10", "Variation 10", "Visa Worksheet", "Bank Worksheet"} {
		if !hasSheet(result.Worksheets, required) {
			return Preview{}, fmt.Errorf("%w: missing worksheet %q", ErrWorkbook, required)
		}
	}
	result.SHA256 = sha256Hex(data)
	byName := make(map[string][]categories.Category)
	for _, category := range appCategories {
		if category.Leaf && category.ArchivedAt == "" {
			key := mappingKey(category.Kind, category.Name)
			byName[key] = append(byName[key], category)
		}
	}

	for _, rowNumber := range append(expenseRows(), incomeRows()...) {
		label, err := f.GetCellValue("Budget 10", cell("A", rowNumber), excelize.Options{RawCellValue: true})
		if err != nil {
			return Preview{}, ErrWorkbook
		}
		label = strings.TrimSpace(label)
		if label == "" {
			continue
		}
		kind := finance.Expense
		if rowNumber >= 37 {
			kind = finance.Income
		}
		item := CategoryRow{ExcelRow: rowNumber, Name: label, Kind: kind}
		if id, ok := categoryMap[rowNumber]; ok {
			for _, category := range byID(appCategories, id) {
				if category.Kind == kind && category.Leaf && category.ArchivedAt == "" {
					item.CategoryID, item.CategoryName = category.ID, category.Path
				}
			}
		} else if matches := byName[mappingKey(kind, label)]; len(matches) == 1 {
			item.CategoryID, item.CategoryName = matches[0].ID, matches[0].Path
		} else if len(matches) > 1 {
			result.Issues = append(result.Issues, Issue{Kind: "ambiguous-category", Sheet: "Budget 10", Cell: cell("A", rowNumber), Message: "More than one active category has this name; select the intended category."})
		}
		if item.CategoryID == 0 {
			result.Unmapped++
			result.Issues = append(result.Issues, Issue{Kind: "unmapped-category", Sheet: "Budget 10", Cell: cell("A", rowNumber), Message: "Map this workbook category to an active category of the same type."})
		}
		for _, source := range []struct {
			sheet string
			dest  *[12]Cell
		}{{"Budget 10", &item.Budget}, {"Actual 10", &item.Actual}, {"Variation 10", &item.Variation}} {
			otherLabel, e := f.GetCellValue(source.sheet, cell("A", rowNumber), excelize.Options{RawCellValue: true})
			if e != nil {
				return Preview{}, ErrWorkbook
			}
			if strings.TrimSpace(otherLabel) != label {
				result.Issues = append(result.Issues, Issue{Kind: "category-mismatch", Sheet: source.sheet, Cell: cell("A", rowNumber), Message: fmt.Sprintf("Category label %q does not match Budget 10 label %q.", strings.TrimSpace(otherLabel), label)})
			}
			for month := 0; month < 12; month++ {
				column := monthColumn(month + 2)
				parsed, e := readCell(f, source.sheet, column, rowNumber)
				if e != nil {
					return Preview{}, e
				}
				source.dest[month] = parsed
				if source.sheet != "Variation 10" {
					result.InputCells++
					if !parsed.Present {
						result.Missing++
						result.Issues = append(result.Issues, Issue{Kind: "missing-value", Sheet: source.sheet, Cell: parsed.Address, Message: "Monthly value is blank; preview does not assume zero."})
					} else if parsed.Invalid != "" {
						result.Issues = append(result.Issues, Issue{Kind: "invalid-value", Sheet: source.sheet, Cell: parsed.Address, Message: parsed.Invalid})
					} else if kind == finance.Expense && source.sheet == "Budget 10" && parsed.Cents < 0 {
						result.Issues = append(result.Issues, Issue{Kind: "invalid-budget", Sheet: source.sheet, Cell: parsed.Address, Message: "Expense budget values must be zero or positive."})
					}
				} else if strings.Contains(strings.ToUpper(parsed.Formula), "#REF!") || strings.HasPrefix(parsed.Raw, "#") {
					result.FormulaErrors++
					result.Issues = append(result.Issues, Issue{Kind: "formula-error", Sheet: source.sheet, Cell: parsed.Address, Message: "Source Variation formula contains an Excel error or broken reference; application Variation will be recalculated."})
				}
				if source.sheet == "Variation 10" && parsed.Invalid != "" && !strings.HasPrefix(parsed.Raw, "#") {
					result.Issues = append(result.Issues, Issue{Kind: "invalid-value", Sheet: source.sheet, Cell: parsed.Address, Message: parsed.Invalid})
				}
			}
		}
		result.Rows = append(result.Rows, item)
		for month := range item.Budget {
			budgetCell, actualCell, variationCell := item.Budget[month], item.Actual[month], item.Variation[month]
			if !budgetCell.Present || !actualCell.Present || !variationCell.Present || budgetCell.Invalid != "" || actualCell.Invalid != "" || variationCell.Invalid != "" {
				continue
			}
			want, e := finance.Variation(kind, budgetCell.Cents, actualCell.Cents)
			if e != nil {
				return Preview{}, ErrWorkbook
			}
			if variationCell.Cents != want {
				result.Issues = append(result.Issues, Issue{Kind: "variation-mismatch", Sheet: "Variation 10", Cell: variationCell.Address, Message: fmt.Sprintf("Source Variation %s differs from the Stage 1 calculation %s.", variationCell.Cents.AUD(), want.AUD())})
				result.Mismatches++
			}
		}
		for _, sheet := range []string{"Budget 10", "Actual 10"} {
			if err := compareAnnual(f, sheet, rowNumber, item); err != nil {
				result.Issues = append(result.Issues, Issue{Kind: "annual-total", Sheet: sheet, Cell: cell("N", rowNumber), Message: err.Error()})
				result.Mismatches++
			}
		}
	}
	mappedRows := make(map[int64]int)
	for _, row := range result.Rows {
		if row.CategoryID == 0 {
			continue
		}
		if previous, exists := mappedRows[row.CategoryID]; exists {
			result.Issues = append(result.Issues, Issue{Kind: "duplicate-category-mapping", Sheet: "Budget 10", Cell: cell("A", row.ExcelRow), Message: fmt.Sprintf("This category is also mapped from workbook row %d.", previous)})
			result.Duplicates++
		}
		mappedRows[row.CategoryID] = row.ExcelRow
	}
	return result, nil
}

func readCell(f *excelize.File, sheet, column string, row int) (Cell, error) {
	address := cell(column, row)
	raw, err := f.GetCellValue(sheet, address, excelize.Options{RawCellValue: true})
	if err != nil {
		return Cell{}, ErrWorkbook
	}
	formula, err := f.GetCellFormula(sheet, address)
	if err != nil {
		return Cell{}, ErrWorkbook
	}
	result := Cell{Sheet: sheet, Address: address, Raw: raw, Formula: formula, Present: strings.TrimSpace(raw) != ""}
	if !result.Present {
		return result, nil
	}
	if strings.HasPrefix(strings.TrimSpace(raw), "#") {
		result.Invalid = "Excel cell contains error " + strings.TrimSpace(raw) + "."
		return result, nil
	}
	cents, err := finance.ParseAUD(raw)
	if err != nil {
		result.Invalid = err.Error()
		return result, nil
	}
	result.Cents = cents
	return result, nil
}

func compareAnnual(f *excelize.File, sheet string, row int, item CategoryRow) error {
	inputs := item.Budget
	if sheet == "Actual 10" {
		inputs = item.Actual
	}
	var values []finance.Cents
	for _, input := range inputs {
		if !input.Present || input.Invalid != "" {
			return nil
		}
		values = append(values, input.Cents)
	}
	annualRaw, err := f.GetCellValue(sheet, cell("N", row), excelize.Options{RawCellValue: true})
	if err != nil || strings.TrimSpace(annualRaw) == "" || strings.HasPrefix(strings.TrimSpace(annualRaw), "#") {
		return errors.New("all twelve monthly values are present but the annual total is blank or invalid")
	}
	annual, err := finance.ParseAUD(annualRaw)
	if err != nil {
		return errors.New("annual total is not a valid AUD amount")
	}
	sum, err := finance.Sum(values...)
	if err != nil {
		return errors.New("twelve-month total exceeds the supported amount range")
	}
	if annual != sum {
		return fmt.Errorf("workbook annual total %s does not equal the twelve-month sum %s", annual.AUD(), sum.AUD())
	}
	return nil
}

func preflight(data []byte) error {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) == 0 || len(z.File) > maxZipEntries {
		return ErrWorkbook
	}
	var total uint64
	for _, entry := range z.File {
		if filepath.IsAbs(entry.Name) || strings.Contains(entry.Name, "..") || entry.UncompressedSize64 > maxExpandedBytes {
			return ErrWorkbook
		}
		total += entry.UncompressedSize64
		if total > maxExpandedBytes {
			return ErrWorkbook
		}
		if !strings.HasPrefix(entry.Name, "xl/worksheets/") || !strings.HasSuffix(entry.Name, ".xml") {
			continue
		}
		reader, err := entry.Open()
		if err != nil {
			return ErrWorkbook
		}
		decoder := xml.NewDecoder(io.LimitReader(reader, int64(maxExpandedBytes)+1))
		for {
			token, err := decoder.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				reader.Close()
				return ErrWorkbook
			}
			start, ok := token.(xml.StartElement)
			if !ok {
				continue
			}
			for _, attribute := range start.Attr {
				if attribute.Name.Local != "r" {
					continue
				}
				if start.Name.Local == "row" {
					n, parseErr := strconv.Atoi(attribute.Value)
					if parseErr != nil || n < 1 || n > maxSheetRows {
						reader.Close()
						return ErrWorkbook
					}
				} else if start.Name.Local == "c" {
					row, parseErr := cellRow(attribute.Value)
					if parseErr != nil || row < 1 || row > maxSheetRows {
						reader.Close()
						return fmt.Errorf("invalid worksheet cell reference %q: %w", attribute.Value, ErrWorkbook)
					}
				}
			}
		}
		if err := reader.Close(); err != nil {
			return ErrWorkbook
		}
	}
	return nil
}

func cellRow(address string) (int, error) {
	firstDigit := strings.IndexFunc(address, unicode.IsDigit)
	if firstDigit <= 0 || firstDigit >= len(address) {
		return 0, ErrWorkbook
	}
	for _, r := range address[:firstDigit] {
		r = unicode.ToUpper(r)
		if r < 'A' || r > 'Z' {
			return 0, ErrWorkbook
		}
	}
	for _, r := range address[firstDigit:] {
		if !unicode.IsDigit(r) {
			return 0, ErrWorkbook
		}
	}
	return strconv.Atoi(address[firstDigit:])
}

func hasSheet(sheets []string, name string) bool {
	for _, sheet := range sheets {
		if sheet == name {
			return true
		}
	}
	return false
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func mappingKey(kind finance.Kind, name string) string {
	return string(kind) + ":" + strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		return unicode.ToLower(r)
	}, strings.Join(strings.Fields(name), " "))
}

func byID(items []categories.Category, id int64) []categories.Category {
	for _, item := range items {
		if item.ID == id {
			return []categories.Category{item}
		}
	}
	return nil
}

func expenseRows() []int {
	rows := make([]int, 0, 29)
	for row := 2; row <= 32; row++ {
		if row != 19 && row != 20 {
			rows = append(rows, row)
		}
	}
	return rows
}

func incomeRows() []int {
	return []int{37, 38, 39, 40, 41}
}

func cell(column string, row int) string { return column + strconv.Itoa(row) }

func monthColumn(column int) string {
	if column <= 26 {
		return string(rune('A' + column - 1))
	}
	return "A" + string(rune('A'+column-27))
}
