package migration

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/AndrewESmith99/Family-Budget/internal/categories"
	"github.com/AndrewESmith99/Family-Budget/internal/finance"
	"github.com/xuri/excelize/v2"
)

func TestAnalyzeReportsMappingMissingValuesBrokenFormulasAndDecember(t *testing.T) {
	data := syntheticWorkbook(t)
	appCategories := []categories.Category{
		{ID: 1, Name: "Power", Path: "Power", Kind: finance.Expense, Leaf: true},
	}
	result, err := Analyze(data, appCategories, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Rows) != 2 || result.Rows[0].CategoryID != 1 || result.Rows[1].CategoryID != 0 {
		t.Fatalf("unexpected category mapping: %+v", result.Rows)
	}
	if result.Rows[0].Budget[11].Cents != 20000 || result.Rows[0].Actual[11].Cents != 15000 {
		t.Fatalf("December values were omitted: budget=%+v actual=%+v", result.Rows[0].Budget[11], result.Rows[0].Actual[11])
	}
	if result.Missing == 0 || result.Unmapped != 1 || result.FormulaErrors != 1 || result.Mismatches == 0 {
		t.Fatalf("expected blank, unmapped, broken formula and annual mismatch issues: %+v", result)
	}
	if result.SHA256 == "" || len(result.Worksheets) != 5 || result.InputCells != 48 {
		t.Fatalf("incomplete preview summary: %+v", result)
	}
	if result.Rows[1].CategoryID != 0 {
		t.Fatal("unmatched category was silently mapped")
	}
}

func TestAnalyzeAcceptsExplicitCategoryMapping(t *testing.T) {
	appCategories := []categories.Category{
		{ID: 14, Name: "Power", Path: "Power", Kind: finance.Expense, Leaf: true},
		{ID: 15, Name: "Wages", Path: "Income / Wages", Kind: finance.Income, Leaf: true},
	}
	result, err := Analyze(syntheticWorkbook(t), appCategories, map[int]int64{37: 15})
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows[1].CategoryID != 15 || result.Rows[1].CategoryName != "Income / Wages" || result.Unmapped != 0 {
		t.Fatalf("explicit mapping not applied: %+v", result.Rows[1])
	}
}

func TestAnalyzeFlagsTwoWorkbookCategoriesMappedToOneApplicationCategory(t *testing.T) {
	f, err := excelize.OpenReader(bytes.NewReader(syntheticWorkbook(t)))
	if err != nil {
		t.Fatal(err)
	}
	for _, sheet := range []string{"Budget 10", "Actual 10", "Variation 10"} {
		if err := f.SetCellValue(sheet, "A3", "Alternate power"); err != nil {
			t.Fatal(err)
		}
	}
	var workbook bytes.Buffer
	if err := f.Write(&workbook); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	appCategories := []categories.Category{{ID: 1, Name: "Power", Kind: finance.Expense, Leaf: true}}
	result, err := Analyze(workbook.Bytes(), appCategories, map[int]int64{2: 1, 3: 1})
	if err != nil {
		t.Fatal(err)
	}
	if result.Duplicates != 1 {
		t.Fatalf("duplicate mapping was not reported: %+v", result.Issues)
	}
}

func TestProvidedExampleWorkbookIsBlankAndReportsBrokenVariationFormulas(t *testing.T) {
	data, err := os.ReadFile("../../docs/BudgetForAndrew.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	result, err := Analyze(data, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Worksheets) != 5 || len(result.Rows) != 34 || result.InputCells != 816 || result.Missing != 816 || result.FormulaErrors != 11 {
		t.Fatalf("source workbook layout changed: sheets=%d rows=%d cells=%d blank=%d formula errors=%d", len(result.Worksheets), len(result.Rows), result.InputCells, result.Missing, result.FormulaErrors)
	}
}

func TestAnalyzeRejectsInvalidOrOversizedWorkbook(t *testing.T) {
	for name, data := range map[string][]byte{"empty": nil, "not Excel": []byte("hello"), "too large": bytes.Repeat([]byte{'x'}, MaxWorkbookBytes+1)} {
		t.Run(name, func(t *testing.T) {
			if _, err := Analyze(data, nil, nil); !errors.Is(err, ErrWorkbook) {
				t.Fatalf("got %v, want ErrWorkbook", err)
			}
		})
	}
	f, err := excelize.OpenReader(bytes.NewReader(syntheticWorkbook(t)))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.SetCellValue("Budget 10", "A257", "out of bounds"); err != nil {
		t.Fatal(err)
	}
	var malformed bytes.Buffer
	if err := f.Write(&malformed); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Analyze(malformed.Bytes(), nil, nil); !errors.Is(err, ErrWorkbook) {
		t.Fatalf("out-of-bounds worksheet row got %v, want ErrWorkbook", err)
	}
}

func syntheticWorkbook(t *testing.T) []byte {
	t.Helper()
	f := excelize.NewFile()
	if err := f.SetSheetName("Sheet1", "Budget 10"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Actual 10", "Variation 10", "Visa Worksheet", "Bank Worksheet"} {
		if _, err := f.NewSheet(name); err != nil {
			t.Fatal(err)
		}
	}
	for _, sheet := range []string{"Budget 10", "Actual 10", "Variation 10"} {
		for row, label := range map[int]string{2: "Power", 37: "Income"} {
			if err := f.SetCellValue(sheet, cell("A", row), label); err != nil {
				t.Fatal(err)
			}
		}
	}
	for column := 2; column <= 13; column++ {
		col := monthColumn(column)
		budgetAmount, actualAmount := 100, 80
		if column == 13 {
			budgetAmount, actualAmount = 200, 150
		}
		for sheet, value := range map[string]int{"Budget 10": budgetAmount, "Actual 10": actualAmount} {
			if err := f.SetCellValue(sheet, cell(col, 2), value); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, entry := range []struct {
		sheet, address string
		value          int
	}{{"Budget 10", "N2", 100}, {"Actual 10", "N2", 230},
		{"Budget 10", "B37", 50000}, {"Budget 10", "M37", 50000}, {"Budget 10", "N37", 100000},
		{"Actual 10", "B37", 50000}, {"Actual 10", "M37", 50000}, {"Actual 10", "N37", 100000},
		{"Variation 10", "B2", 2000}, {"Variation 10", "M2", 5000}} {
		if err := f.SetCellValue(entry.sheet, entry.address, float64(entry.value)/100); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.SetCellFormula("Variation 10", "H2", "=#REF!"); err != nil {
		t.Fatal(err)
	}
	var buffer bytes.Buffer
	if err := f.Write(&buffer); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}
