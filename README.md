# Family Budget

Family Budget is a single-user household budgeting application for Australia.
Stage 1 covers calendar-year budgets, manual Actuals, Variation and historical
monthly Excel figures.

**M01 — Project foundation.** The executable checks the selected configuration
and exits. It does not listen for requests, create directories, open a database
or run migrations. No service has been deployed.

## Check the configuration

Use Go 1.24.4 or a compatible newer version. M01 uses the standard library only.
Run these commands from the repository root.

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

These profiles use the proposed locations from the assessment. The command
only reports the selection. Separate service accounts, filesystem permissions,
HTTPS hostnames, credentials and database isolation still require deployment
and UAT. Keep environment selection in protected deployment configuration.

## Development checks

```sh
gofmt -l cmd internal
go build ./...
go test ./...
go test -race ./...
go vet ./...
~/go/bin/staticcheck ./...
```

Tests use synthetic inputs. Never use LIVE data for automated testing.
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
