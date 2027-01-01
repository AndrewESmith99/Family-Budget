# Family Budget

Family Budget is a single-user household budgeting application for Australia.
Stage 1 covers calendar-year budgets, manual Actuals, Variation and historical
monthly Excel figures.

**M03 — Financial calculations and dates.** The finance package runs
independently of SQLite. The executable can check a configuration or
explicitly initialise the TEST database. No web service has been deployed.

## Check the configuration

Use Go 1.24.4 or a compatible newer version with CGO enabled and a C compiler.
The pinned `go-sqlite3` driver builds its bundled SQLite by default. Run these
commands from the repository root.

```sh
go build -o ./bin/family-budget ./cmd/family-budget
FAMILY_BUDGET_ENV=TEST ./bin/family-budget check-config
```

Expected output for TEST

```text
Family Budget TEST
Listener 127.0.0.1:8081
Data directory /var/lib/family-budget-test
```

The process requires an explicit, case-sensitive `FAMILY_BUDGET_ENV`. Missing
or invalid values cause a non-zero exit. A single setting selects both the
loopback address and the storage directory to avoid mixing environments.

| Profile | Planned local listener | Planned storage |
|---|---|---|
| TEST | `127.0.0.1:8081` | `/var/lib/family-budget-test` |
| LIVE | `127.0.0.1:8082` | `/var/lib/family-budget-live` |

These profiles use the proposed locations from the assessment. The
`check-config` command only reports the selection. Separate service accounts, filesystem permissions,
HTTPS hostnames, credentials and database isolation still require deployment
and UAT. Keep environment selection in protected deployment configuration.

## Initialise the TEST database

For a configured TEST installation, run the following as the dedicated TEST
user. The private directory `/var/lib/family-budget-test` must already exist
and must not be a symbolic link. The command refuses LIVE. Routine development
only needs the automated checks below, which create their own temporary files.

```sh
FAMILY_BUDGET_ENV=TEST ./bin/family-budget migrate
```

This creates `family-budget.sqlite3` with owner-only access if missing.
The normal database open operation requires an existing, current schema.
Only [migration 001](migrations/family_budget_stage1_001.sql) is embedded.
It owns its transaction and records its version. Repeating the command checks
the existing schema without reapplying completed migrations to the file.
The proposed migration 002 remains outside the executable.

The driver enables and verifies foreign keys, recursive triggers and JSON
support on each connection. The pool permits one open connection per database.
Existing object definitions are compared with a reference schema built in
memory. Unrecognised, altered or newer schemas stop the command. If validation
fails, preserve the file and investigate the mismatch before retrying.

## Financial calculations

[`internal/finance`](internal/finance) uses signed 64-bit AUD cents and checked
arithmetic. Run `go test ./internal/finance` to check the calculations without
opening a database. The tests include the fictitious January 2027 UAT figures.

- `ParseAUD` accepts plain dollars or formatted amounts such as `-$1,234.50`.
  It reports missing values separately and rejects fractional cents. Callers
  must resolve errors before including an amount in a total.
- Use `DD/MM/YYYY` for display and `YYYY-MM-DD` for storage. Dates are calendar
  days within the schema's 1900–2200 year range. Keep them independent of
  timestamp time zones.
- Favourable variations are positive. Income uses Actual minus Budget.
  Expenses use Budget minus Actual. Surplus uses income minus expenses.
- Supply monthly budgeted expense totals in January–December order for annual
  contingency. For example, $0.05 in January and $0.05 in December produce
  a $0.02 annual reserve when all other months are zero.
- Rollover percentages are decimal strings such as `5` or `-2.75`. The
  calculation uses an exact fraction and rounds the adjusted amount once.
  A decrease greater than 100% is invalid because budgets cannot be negative.
- Manual entries must be non-zero. Negative amounts require a reversal
  reason. Entry storage and category selection belong to the later Actual
  workflow in Stage 1.

## Development checks

```sh
gofmt -l cmd internal migrations
go mod verify
go build ./...
go test ./...
go test -race ./...
go vet ./...
~/go/bin/staticcheck ./...
```

Tests use synthetic inputs. The optional SQLite CLI compatibility test runs
when `sqlite3` is installed. Never use LIVE data for automated testing.
The cleared example and blank UAT workbook are already tracked. Git ignores
new spreadsheets and CSVs, but changes to tracked files remain visible to Git.
Keep populated workbooks, completed UAT records, databases, backups and secrets
outside the repository. Review the staged diff before every commit.

## Stage 1 decisions

The [owner's responses in section 10](docs/family_budget_stage1_assessment_and_plan_v2_1.md#10-decisions-requiring-your-approval)
resolve the earlier assessment questions. These rules guide future milestones.

- For cash-flow budgeting only, reserve 10% of each month's total budgeted
  expenses, including Travel and Capital Expenses. Round half-up to cents
  each month and sum the monthly amounts for the year. Show the reserve
  separately from Actuals and ordinary expense totals.
- Record a documented refund against its original category in the refund month.
- Apply percentage rollover to both income and expenses. Round each monthly
  leaf amount half-up to cents.
- The cleared workbook's `10` means 2010. Use its 29 expense and five income
  names as starting categories. Resolve missing imported amounts explicitly
  before publication.

## Project documents

- [Stage 1 specification](docs/family_budget_stage1_v2_1.md)
- [Assessment, milestone plan and decisions](docs/family_budget_stage1_assessment_and_plan_v2_1.md)
- [Migration 002 proposal for review](docs/family_budget_stage1_migration_002_proposal.md)
- [Roadmap](docs/family_budget_roadmap_v2_1.md)
- [Master specification](docs/family_budget_master_v2_1.md)
- [Development and release instructions](AGENTS.md)
