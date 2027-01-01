# Family Budget — Project initialisation and Stage 1 assessment

**Assessment date** 01/01/2027  
**Project** `~/projects/family-budget`  
**Scope** Stage 1 planning and assessment only  
**Status** Ready for design decisions and approval against the v2.1 specifications

[Go to the eight decisions and record your responses](#10-decisions-requiring-your-approval)

The documentation review, environment assessment, workbook inspection and disposable database validation are complete.

**Recommendation** Proceed with the proposed Go and SQLite architecture once the financial policy questions and database safeguards below have been resolved and implementation has been authorised.

The example Excel workbook reveals several differences between the existing spreadsheet calculations and the proposed application rules. The most significant is how the household calculates contingency.

The assessment involved no application code, project file changes, software installation, Git commits or deployment. This review document was added afterwards at the project owner's request. All proposals remain subject to review.

## 1. Development environment assessment

### 1.1 Installed development environment

| Component | Detected version or status | Assessment |
|---|---|---|
| Operating system | Debian 13.6 (Trixie) | Suitable |
| Virtualisation | LXC | Confirmed |
| Architecture | Linux AMD64 | Suitable |
| Development user | `developer` | Correct |
| Time zone | Australia/Sydney | Correct |
| Go | 1.24.4 | Available |
| SQLite | 3.46.1 | Meets specification |
| SQLite development headers | 3.46.1 | Installed |
| Git | 2.47.3 | Installed |
| GCC | 14.2.0 | Installed |
| CGO | Enabled | Suitable |
| code-server | 4.146.0 | Installed |
| Tailscale | 1.104.7 | Installed |
| Python | 3.13.5 | Available |
| Available disk space | Approximately 14 GB | Sufficient for initial development |

SQLite STRICT tables and JSON support were verified. Tailscale connectivity, systemd service operation, HTTPS configuration and Proxmox automatic startup remain unverified.

### 1.2 Development and testing tools

| Tool | Purpose |
|---|---|
| `go build` | Compilation |
| `go test` | Automated testing |
| `go vet` | Static analysis |
| `gofmt` | Source formatting |
| Staticcheck 2026.2.2 | Additional static analysis |
| gopls 0.24.0 | Go language server |
| Delve 1.27.2 | Debugging |
| `sqlite3` | Database inspection and validation |
| `curl` | HTTP testing |
| `make` | Optional build automation |
| Pandoc | Documentation conversion |
| `sha256sum` | File integrity checks |

Staticcheck, gopls and Delve are installed in `~/go/bin`, outside the current shell's `PATH`. They remain accessible through their full paths.

### 1.3 Existing project structure at assessment

```text
family-budget/
├── AGENTS.md
├── cmd/
├── code/
├── docs/
│   ├── BudgetForAndrew.xlsx
│   ├── family_budget_master_v2_1.html
│   ├── family_budget_master_v2_1.md
│   ├── family_budget_roadmap_v2_1.html
│   ├── family_budget_roadmap_v2_1.md
│   ├── family_budget_stage1_v2_1.html
│   ├── family_budget_stage1_v2_1.md
│   └── family_budget_stage1_uat_v2_1.xlsx
├── internal/
├── migrations/
│   └── family_budget_stage1_001.sql
├── scripts/
├── tests/
└── web/
```

The project directories outside `docs/` and `migrations/` were empty. There was no Go module, application source code, `.gitignore` or project README.

### 1.4 Git repository status

**Requires investigation before implementation.** The `.git` directory appeared empty and read-only within the execution environment. Git returned the following error.

```text
fatal: not a git repository (or any of the parent directories): .git
```

The branch, commit history, remote repository, tracked files and outstanding changes could not be confirmed. This may reflect limited visibility in the execution environment. Verify the existing repository before considering any Git initialisation.

Treat `BudgetForAndrew.xlsx` as private source material and exclude it from Git. Only sanitised, explicitly approved fixtures should be considered for version control.

### 1.5 Missing dependencies

No additional system software is immediately required for planning. The following proposed Go packages have not been installed or added to the project.

| Proposed package | Purpose |
|---|---|
| `github.com/mattn/go-sqlite3` | SQLite database driver |
| `golang.org/x/crypto/argon2` | Password hashing |
| `github.com/xuri/excelize/v2` | Historical Excel workbook reading |

Select and pin compatible package versions during implementation. Review the Go toolchain for security and compatibility before deployment. Browser automation tools were unavailable and are optional for initial development.

## 2. Requirements summary

### 2.1 Documentation reviewed

| Document | Review result |
|---|---|
| [Master specification](family_budget_master_v2_1.md) | Long-term requirements reviewed |
| [Development roadmap](family_budget_roadmap_v2_1.md) | Six-stage structure reviewed |
| [Stage 1 specification](family_budget_stage1_v2_1.md) | Immediate implementation requirements reviewed |
| [Stage 1 UAT workbook](family_budget_stage1_uat_v2_1.xlsx) | All four worksheets and 31 acceptance cases reviewed |
| [Migration 001](../migrations/family_budget_stage1_001.sql) | Reviewed and executed against disposable databases |
| [Example budget workbook](BudgetForAndrew.xlsx) | Worksheet structure, categories, formulas and migration implications examined |
| [AGENTS.md](../AGENTS.md) | Development and release instructions reviewed |

The HTML and Markdown documents contain equivalent substantive requirements. The Stage 1 specification determines immediate scope.

### 2.2 Stage 1 functional requirements

Stage 1 replaces the monthly spreadsheet budgeting workflow.

| Area | Required functionality |
|---|---|
| Authentication | Single administrator, login, logout, password changes and session expiry |
| Financial years | Create and select calendar years |
| Categories | Income and expense hierarchies, ordering and archival |
| Budget | Twelve monthly columns, annual totals and editable leaf categories |
| Revisions | Immutable original budget, revised snapshots, reasons and history |
| Rollover | Unchanged, percentage-adjusted and blank budgets |
| Actual | Manual entries, editing, soft deletion, restoration and drill-down |
| Variation | Original/current comparisons and favourable or unfavourable results |
| Contingency | Separate 10% budget reserve |
| Migration | Historical monthly Excel figures, mapping, preview and reconciliation |
| Settings | Ordinary application preferences and account security |
| TEST environment | Blank budgets, deterministic sample data and controlled reset |
| LIVE environment | Separate protected production instance |
| Recovery | Manual consistent backup and tested restoration |

### 2.3 Non-functional requirements

- Go application with SQLite persistence and single-user browser access.
- Private HTTPS through Tailscale and responsive server-rendered HTML.
- Desktop, iPad and iPhone compatibility with keyboard and touch controls.
- Persistent audit history and transactional financial changes.
- Versioned database migrations and automated financial and integration tests.
- Automatic service restart following failure.
- Separate TEST and LIVE credentials, databases and storage.
- Australian English, AUD, DD/MM/YYYY and 24-hour time.

### 2.4 Financial calculation rules

| Calculation | Rule |
|---|---|
| Monetary storage | Signed 64-bit integer cents |
| Financial year | 1 January to 31 December |
| Budget amounts | Positive magnitudes or zero |
| Manual actuals | Positive normally, negative for documented reversals |
| Expense variation | Budget − Actual |
| Income variation | Actual − Budget |
| Budget surplus | Budget income − Budget expenses |
| Actual surplus | Actual income − Actual expenses |
| Surplus variation | Actual surplus − Budget surplus |
| Contingency | 10% of the approved expense basis |
| Adjusted budget surplus | Budget surplus − Contingency |
| Annual totals | Sum of monthly amounts |
| Parent categories | Aggregate underlying leaf categories |

- Parse monetary input using exact decimal arithmetic. Never use binary floating-point for financial calculations.
- Recognise purchases on the purchase date. Exclude internal transfers and credit-card repayments from Actual.
- Preserve the original published budget indefinitely.
- Count only one authoritative Actual source per category and month.
- Distinguish missing imported amounts from genuine zeros.
- Keep contingency outside Actual expenses.

### 2.5 Acceptance fixture

Independent calculations using integer cents confirmed the expected figures in the UAT workbook's **Sample budget** worksheet.

| January 2027 | Budget | Actual | Variation |
|---|---:|---:|---:|
| Salary | $8,000.00 | $8,000.00 | $0.00 |
| Housing | $2,500.00 | $2,500.00 | $0.00 |
| Groceries | $1,200.00 | $1,350.00 | −$150.00 |
| Utilities | $400.00 | $350.00 | +$50.00 |
| Transport | $600.00 | $500.00 | +$100.00 |
| Other | $800.00 | $700.00 | +$100.00 |
| **Total expenses** | **$5,500.00** | **$5,400.00** | **+$100.00** |
| **Surplus** | **$2,500.00** | **$2,600.00** | **+$100.00** |

| Reserve calculation | Expected result |
|---|---:|
| Contingency | $550.00 |
| Reserve-adjusted budget surplus | $1,950.00 |

All remaining months contain zero amounts for this fictitious fixture.

### 2.6 Deferred functionality

| Stage | Deferred functionality |
|---|---|
| **2 — Accounts** | Bank and credit-card registers, balances, CSV imports, supplier rules, transaction splits, linked transfers and refunds, reconciliation |
| **3 — Planning** | Recurring transactions, planned expenditure, forecasts and minimum-balance alerts |
| **4 — Analysis** | Advanced dashboards, charts, reports, exports, themes and year comparisons |
| **5 — Operations** | Automated backups, retention, notifications, comprehensive restore facilities, diagnostics and automated installation |
| **6 — Refinement** | Attachments, installable PWA, Home Screen integration and further mobile optimisation |

Stage 1 still requires responsive browser access and manual database recovery.

## 3. Specification inconsistencies and open questions

### 3.1 Example Excel workbook assessment

| Worksheet | Stage 1 treatment |
|---|---|
| Budget 10 | Monthly budget migration |
| Actual 10 | Monthly historical Actual migration |
| Variation 10 | Historical evidence and comparison |
| Visa Worksheet | Defer transaction migration to Stage 2 |
| Bank Worksheet | Defer transaction migration to Stage 2 |

The three budgeting worksheets use the following general structure.

| Location | Contents |
|---|---|
| Column A | Category names |
| Columns B–M | January–December |
| Column N | Annual total |
| Rows 2–32 | Expense category area |
| Row 33 | Expense subtotal |
| Row 34 | Contingency |
| Row 35 | Expenses including contingency |
| Rows 37–41 | Income categories |
| Row 42 | Income subtotal |

The workbook provides 29 named expense rows and five named income rows.

**Important finding.** All 408 candidate monthly detail cells in each of the Budget and Actual sheets are blank. The workbook appears to be an example or cleared template. It is suitable for developing category mappings and identifying spreadsheet behaviour. Historical amounts cannot be reconciled from this copy.

A populated, appropriately approved workbook will eventually be required for historical migration acceptance. Automated tests must use fictitious data.

### 3.2 Contingency calculation — significant discrepancy

The spreadsheet uses this calculation in `Budget 10!N34`.

```excel
=(N33-SUM(N27:N28))/10
```

It excludes **Travel** and **Capital Expenses**. The monthly contingency cells divide the annual reserve equally across 12 months.

Stage 1 proposes 10% of each month's budgeted expenses, with the annual reserve calculated by adding the monthly reserves.

Consider an illustrative annual expense budget of $60,000 containing $6,000 travel and $4,000 capital expenditure.

| Method | Annual contingency |
|---|---:|
| Existing spreadsheet | $5,000.00 |
| Proposed Stage 1 specification | $6,000.00 |

**Recommendation.** Confirm whether the exclusions and equal monthly distribution are intentional household policy. The preferred option is the Stage 1 monthly calculation across all expenses, subject to approval.

### 3.3 December omissions

| Cell | Category | Existing formula |
|---|---|---|
| N2 | Electricity | `SUM(B2:L2)` |
| N11 | Health Insurance | `SUM(B11:L11)` |

Both annual totals omit December, which is column M. Calculate application totals from all twelve months and identify conflicting spreadsheet totals during migration.

### 3.4 Broken and displaced Variation references

The Variation worksheet contains **11 formulas with `#REF!`** and **five additional formulas referencing a different budget month**. Examples of broken references include `H2`, `J2`, `L2`, `I5` and `G21`. The spreadsheet also suppresses some variation results when the monthly Actual expense subtotal is zero.

Preserve supplied variation evidence, report discrepancies during migration and calculate displayed variations from the approved Budget and Actual figures.

### 3.5 Other outstanding decisions

| Issue | Finding | Recommendation |
|---|---|---|
| Workbook year | The suffix `10` does not establish the year | Require explicit year confirmation |
| Refund timing | Proposed policy remains unapproved | Reduce the original category in the refund month |
| Contingency rounding | Monthly rounding remains proposed | Round half-up to cents monthly and sum the results |
| Blank Excel cells | Example contains empty input cells | Flag missing values and require explicit resolution |
| Percentage rollover | UAT applies increases to income and expenses | Apply to both, with preview |
| Category hierarchy | Workbook is largely flat | Preserve existing names and seek approval for grouping |
| Historical category changes | Adding children to a previously used leaf could affect rollups | Prevent changes that would invalidate historical totals |
| Source switching | Historical-to-manual switching is defined, reversing that switch is unclear | Require explicit preview and audit for any switch |
| Settings | Ordinary preferences are unspecified | Agree on the minimum Stage 1 settings before building that screen |

### 3.6 Documentation version discrepancy

The master specification's filename identifies version 2.1, while its internal heading identifies version 2.0. The roadmap and Stage 1 specification both identify version 2.1. Correct the discrepancy when changes to the specification are authorised.

## 4. Database schema assessment

### 4.1 Validation results

The supplied migration ran unchanged against disposable SQLite databases using synthetic financial records.

**Migration 001 executed successfully.**

| Validation | Result |
|---|---|
| SQL migration execution | PASS |
| STRICT tables | 14 confirmed |
| Views | 2 confirmed |
| Explicit indexes | 3 confirmed |
| Triggers | 8 confirmed |
| Foreign-key relationships | 17 confirmed |
| Migration version | 1 confirmed |
| JSON validation | PASS |
| SQLite integrity check | PASS |
| Foreign-key consistency check | PASS |
| Manual SQLite backup | PASS |
| Restoration into separate database | PASS |
| Restored financial totals | PASS |
| Restored historical and audit records | PASS |

The supplied SQL file remains unchanged. Disposable database files were removed automatically after validation. These results establish database-level behaviour. Application integration and user acceptance testing remain outstanding.

### 4.2 Table structure and relationships

| Domain | Tables | Assessment |
|---|---|---|
| Migration control | `schema_migrations` | Suitable foundation |
| Authentication | `app_user`, `sessions` | Suitable single-user design |
| Configuration | `app_settings` | Flexible JSON preferences |
| Financial structure | `financial_years`, `categories` | Appropriate |
| Budget | `budget_versions`, `budget_amounts` | Good snapshot model |
| Manual Actual | `manual_actuals` | Supports correction and recovery |
| Historical data | `historical_actuals`, `historical_variations` | Preserves source detail |
| Source authority | `actual_source` | Good double-counting control |
| Workbook migration | `migration_runs` | Suitable foundation |
| Audit | `audit_events` | Appropriate append-only design with caveats |

The schema is appropriately sized for Stage 1. Each financial year links to budget versions and each version to monthly category amounts. Categories reference their parents. Import runs link to imported values. Household data volumes make full-year snapshots a practical way to preserve revisions without complex reconstruction.

### 4.3 Financial integrity tests

| Attempted operation | Result |
|---|---|
| Create a second administrator | Rejected |
| Insert malformed JSON | Rejected |
| Create duplicate sibling categories | Rejected |
| Create a directly self-referencing category | Rejected |
| Reference a missing category | Rejected |
| Insert month 13 | Rejected |
| Insert a negative budget | Rejected |
| Insert fractional cents | Rejected |
| Change the fixed contingency rate | Rejected |
| Alter published budget amounts | Rejected |
| Delete published budget versions | Rejected |
| Insert an invalid calendar date | Rejected |
| Enter a zero-value manual transaction | Rejected |
| Permanently delete a manual Actual | Rejected |
| Soft-delete without a reason | Rejected |
| Update or delete an audit event directly | Rejected |

The `current_budget` view continued to show the latest published budget when a newer draft existed.

### 4.4 Prevention of double-counting

The `monthly_actual` view correctly selected the authoritative source during testing.

| Historical amount | Manual amount | Selected mode | Reported Actual |
|---:|---:|---|---:|
| $150.00 | $120.00 | Historical | $150.00 |
| $150.00 | $120.00 | Manual | $120.00 |
| $150.00 | $120.00 deleted | Manual | No active amount |
| $150.00 | $120.00 restored | Manual | $120.00 |

Historical records without a matching `actual_source` row are omitted from reporting. The migration service must create the historical record and its source-selection record within the same transaction.

### 4.5 Integrity gaps requiring attention

The specification assigns several rules to Go. Database testing confirmed the following gaps.

| Operation currently permitted by SQL | Risk |
|---|---|
| Create a multi-level category cycle | Invalid hierarchy |
| Mix income and expense branches | Incorrect aggregation |
| Post amounts to parent categories | Double-counting |
| Change the kind of a used category | Historical reclassification |
| Publish an incomplete budget | Missing amounts |
| Skip revision numbers | Inconsistent history |
| Enter undocumented negative Actual amounts | Unexplained reversals |
| Modify or delete historical source rows | Loss of imported evidence |
| Commit the same workbook hash more than once | Duplicate migration |
| Select historical mode without historical data | Missing Actual amounts |
| Change financial records without an audit event | Incomplete audit history |

### 4.6 Two important SQLite configuration findings

**Foreign-key enforcement**

Foreign keys were enabled during migration but disabled on a fresh connection using the available SQLite library defaults. Every application database connection must enable and verify foreign keys. See [SQLite's foreign-key documentation](https://www.sqlite.org/foreignkeys.html).

**Replacement operations and audit protection**

Testing reproduced replacement of an existing audit record and published budget version using SQLite replacement operations under the default recursive-trigger setting. Enabling recursive triggers prevented the tested replacements, including replacement of manual Actual records. See [SQLite's conflict resolution documentation](https://sqlite.org/lang_conflict.html).

Require both settings on every connection and prohibit `INSERT OR REPLACE` for protected financial records.

### 4.7 Proposed schema improvements — approval required

Retain migration 001 as supplied and consider a small, separately reviewed migration 002.

| Proposed improvement | Purpose | Priority |
|---|---|---|
| Protect historical Actual and Variation rows from update and deletion | Preserve imported evidence | High |
| Unique committed workbook hash | Prevent repeated workbook commits | High |
| Enforce one active draft per financial year | Simplify revision concurrency | Medium |
| Strengthen historical source consistency | Prevent missing authority records | High |
| Improve publication validation | Prevent incomplete published snapshots | High |
| Review additional indexes after representative query testing | Avoid unnecessary indexes | Low |

Go should also enforce category rules, audit creation, transaction boundaries, checked arithmetic and stale-edit detection.

**No schema amendments have been made.**

### 4.8 Future migration suitability

The existing `schema_migrations` table is a sufficient starting point. The migration runner has the following responsibilities.

- Apply migrations in numeric order and verify the current schema version before proceeding.
- Avoid re-executing completed migrations.
- Respect migration 001's existing transaction boundaries.
- Stop immediately on failure and reject unsupported newer schema versions.
- Preserve published budgets, identifiers, imported evidence and audit history.

Direct re-execution of migration 001 failed because its tables already existed. This is expected for a one-time migration.

## 5. Recommended application architecture

### 5.1 Overall design

A single Go application with clearly separated responsibilities suits a single-user household application in an LXC container.

```text
 Desktop / iPad / iPhone
            │
      Private HTTPS
         Tailscale
            │
      Go HTTP server
            │
    Authentication / CSRF
            │
      HTTP handlers
            │
     Business services
            │
    Financial calculations
            │
      SQLite data access
            │
       SQLite database
```

### 5.2 Technology recommendations

| Component | Recommendation | Reason |
|---|---|---|
| HTTP server | Go `net/http` | Sufficient routing and middleware support |
| HTML | Go `html/template` | Simple server-rendered pages |
| CSS | Local responsive CSS | Small deployment footprint |
| JavaScript | Minimal local JavaScript | Touch controls and interactive forms |
| HTMX | Optional, introduced selectively | Useful for partial grid updates |
| Database API | Go `database/sql` | Standard interface and transactions |
| SQLite driver | `mattn/go-sqlite3` | Compatible with the available CGO toolchain |
| Database queries | Parameterised SQL | Explicit financial behaviour |
| Password hashing | Argon2id | Meets security requirements |
| Excel migration | Excelize | Workbook inspection and cell access |
| Logging | Go `log/slog` | Structured operational logging |
| Testing | Go `testing` and `httptest` | Standard-library test coverage |
| Service management | systemd | Matches deployment environment |

Avoid an ORM, frontend framework, separate API server and container orchestration. The proposed SQLite driver requires CGO and a C compiler. GCC and SQLite development headers are installed. The [driver documentation](https://github.com/mattn/go-sqlite3) describes system SQLite linkage.

### 5.3 Financial calculation design

Use a dedicated Go package without HTTP or database dependencies. The following responsibilities can then be tested independently.

- Exact conversion between decimal AUD input and cents.
- Checked addition, subtraction and percentage calculations.
- Category aggregation and monthly and annual totals.
- Variation calculations.
- Contingency calculations.
- Rollover adjustments.

### 5.4 Database access

Initially use one open SQLite database connection per environment. This simplifies write serialisation and transaction handling at the cost of reduced concurrency during database operations.

All material financial changes should include their audit event in the same transaction. Workbook parsing and lengthy previews should occur outside financial write transactions.

### 5.5 Authentication and security

- Protected local administrator creation with no default password.
- Salted Argon2id password hashes.
- Random session tokens stored as hashes.
- Secure, HttpOnly and SameSite cookies.
- CSRF validation and login rate limiting.
- Session expiry and revocation.
- Authentication checks on all private routes.
- Upload size limits and workbook validation.
- Sensitive information excluded from operational logs.
- No browser caching of private financial pages.

See OWASP's [password storage guidance](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html) and [session management guidance](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html).

### 5.6 Responsive user interface

Retain the familiar Excel layout while improving navigation.

```text
┌─────────────────────────────────────────────────────────┐
│ FAMILY BUDGET                         TEST        2027  │
├─────────────────────────────────────────────────────────┤
│ Home    Budget    Actual    Variation    Categories     │
├─────────────────────────────────────────────────────────┤
│ Budget                  Original ○       Current ●      │
├─────────────────────────────────────────────────────────┤
│ Category         Jan       Feb       Mar   ...   Annual │
│                                                         │
│ Income                                                  │
│   Salary                                                │
│                                                         │
│ Expenses                                                │
│   Housing                                               │
│   Groceries                                             │
│   Utilities                                             │
├─────────────────────────────────────────────────────────┤
│ Total expenses                                          │
│ Budget surplus                                          │
│ Contingency                                             │
│ Adjusted surplus                                        │
└─────────────────────────────────────────────────────────┘
```

The category column and month headings should remain visible while scrolling. All twelve months should remain accessible on narrow screens.

### 5.7 TEST and LIVE separation

Use the same compiled application with separate protected deployment configurations.

| Resource | TEST | LIVE |
|---|---|---|
| Service | `family-budget-test` | `family-budget-live` |
| Service user | `fambudget-test` | `fambudget-live` |
| Proposed local port | 8081 | 8082 |
| Private HTTPS hostname | Separate TEST hostname | Separate LIVE hostname |
| Data directory | `/var/lib/family-budget-test/` | `/var/lib/family-budget-live/` |
| Database | Independent | Independent |
| Credentials | Independent | Independent |
| Session secrets | Independent | Independent |
| Sample data | Enabled | Prohibited |
| Reset | Confirmed TEST operation only | Prohibited |
| Identification | Permanent TEST banner | Clear LIVE identification |

These names and ports are proposals. Separate hostnames support session isolation. Filesystem permissions must prevent TEST from modifying LIVE storage. Neither environment has been created.

### 5.8 Manual backup and recovery procedure

Provide the following procedure from the first operational Stage 1 release.

1. Confirm the environment and source database.
2. Select a new, protected backup destination.
3. Pause application writes when collecting a complete recovery bundle.
4. Create a consistent SQLite backup using the SQLite backup facility.
5. Include retained source workbooks, migration reports and necessary protected configuration.
6. Generate a checksum and record the application and schema versions.
7. Validate the backup using integrity and foreign-key checks.
8. Restore into a separate disposable location.
9. Compare published budgets, Actual totals, historical evidence and audit history.
10. Retain the verified backup securely.

The following examples assume verified source and destination paths.

```bash
sqlite3 -readonly "$SOURCE_DB" ".backup '$BACKUP_DB'"
```

Validate the backup copy.

```bash
sqlite3 -readonly "$BACKUP_DB" \
  "PRAGMA integrity_check; PRAGMA foreign_key_check;"
```

Expect `ok` and no foreign-key violations. The [SQLite online backup facility](https://www.sqlite.org/backup.html) provides a consistent database snapshot.

The assessment exercised `.backup` and `.restore` using a synthetic disposable database. Original and restored financial totals matched. LIVE restoration would require explicit approval, a safety backup and a controlled recovery procedure. Comprehensive automated backups remain Stage 5.

## 6. Proposed project directory structure

Retain the existing directories and build on them.

```text
family-budget/
├── AGENTS.md
├── README.md
├── .gitignore
├── go.mod
├── go.sum
├── cmd/
│   └── family-budget/
│       └── main.go
├── internal/
│   ├── config/
│   ├── database/
│   ├── finance/
│   ├── auth/
│   ├── audit/
│   ├── categories/
│   ├── budget/
│   ├── actual/
│   ├── migration/
│   ├── testdata/
│   └── httpserver/
├── migrations/
│   ├── family_budget_stage1_001.sql
│   └── [future approved migrations]
├── web/
│   ├── templates/
│   │   ├── layouts/
│   │   ├── components/
│   │   └── pages/
│   └── static/
│       ├── css/
│       └── js/
├── tests/
│   ├── integration/
│   └── fixtures/
├── scripts/
└── docs/
    ├── [existing specifications and review documents]
    ├── installation.md
    ├── backup-and-restore.md
    ├── testing.md
    └── decisions.md
```

Package-specific unit tests should sit alongside their Go source files. Leave the existing empty `code/` directory untouched until its intended purpose is confirmed. Keep runtime databases, backups, uploaded workbooks, credentials and environment secrets outside the source repository.

## 7. Stage 1 implementation milestones

The proposed plan divides Stage 1 into **15 independently reviewable milestones**. Each milestone should produce a working increment with tests and documentation updates. Commits remain subject to explicit approval.

The UAT numbers below refer to the supplied acceptance workbook. For example, 001 means UAT-001.

| ID | Objective and implementation tasks | Depends on | Deliverable and completion criteria | Automated tests | UAT |
|---|---|---|---|---|---|
| **M01** | Establish project foundation, verify Git, initialise approved module, exclusions and configuration | Approval | Application builds with safe configuration defaults | Configuration validation and startup | 001 |
| **M02** | Database connection, migrations and integrity safeguards | M01 | Clean database initialises once, invalid schema rejected | Migration, rollback, constraints and connection settings | 025 |
| **M03** | Implement exact money and date calculations | M01, policy approval | Independently tested financial package | Decimal parsing, overflow, leap years, rounding and signs | 008–011, 014–015 |
| **M04** | Authentication, sessions and access control | M02 | Protected application with administrator setup and logout | Passwords, expiry, CSRF, rate limiting and access rejection | 004–005 |
| **M05** | Audit service and transactional change handling | M02, M04 | Material changes and audit events commit together | Rollback, append-only protection and redaction | 012–013, 016 |
| **M06** | Financial years and category hierarchy | M03–M05 | Create, order and archive categories safely | Cycles, mixed branches, historical restrictions and leaf checks | 006–007, 020 |
| **M07** | Original budget creation and publication | M06 | Complete 12-month revision 0 with accurate totals | Completeness, rollups, publication and immutability | 006–009 |
| **M08** | Budget revision lifecycle | M07 | Immutable original and selectable revised snapshots | Sequential revisions, stale saves and discarded drafts | 016–017 |
| **M09** | Budget rollover | M08 | Preview and confirm unchanged, adjusted and blank rollover | Rounding, source preservation and duplicate-year rejection | 018–019 |
| **M10** | Manual Actual entry lifecycle | M06–M07 | Create, edit, delete and restore audited entries | Dates, reversals, invalid categories and active totals | 010, 012–015 |
| **M11** | Variation, contingency and year summary | M08, M10 | Correct original/current comparisons and reserve totals | Fixture reconciliation and monthly/annual calculations | 008–011, 016 |
| **M12** | Excel migration preview | M06–M07 | Workbook structure, mapping, source cells and exception report | Synthetic workbook fixtures, missing values, broken formulas and December | 021 |
| **M13** | Atomic historical import and source switching | M10–M12 | Reviewed imports preserve evidence and prevent overlapping Actuals | Duplicate hashes, rollback, source precedence and audit | 022–024 |
| **M14** | TEST management, isolation and responsive interface completion | M04–M13 | Controlled reset, sample fixture, environment separation and usable grids | Reset guards, fixture repeatability, isolated databases and HTTP rendering | 001–003, 027–030 |
| **M15** | Deployment documentation, recovery and release acceptance | M14 | TEST release candidate, verified recovery procedure and completed UAT | Full regression, restart persistence and backup restoration | 025–026, 031 and full regression |

### Recommended review checkpoints

| Checkpoint | Milestones | Review outcome |
|---|---|---|
| Foundation | M01–M05 | Secure and testable application foundation |
| Budgeting | M06–M09 | Complete original and revised budget workflow |
| Actual and Variation | M10–M11 | Core monthly budgeting replacement |
| Historical migration | M12–M13 | Verified workbook import |
| Release preparation | M14–M15 | Stage 1 acceptance candidate |

Basic user interface functionality should accompany each functional milestone. M14 completes cross-device usability and environment-specific acceptance. No delivery dates or development estimates have been assumed.

## 8. Testing strategy

### 8.1 Automated testing

| Test type | Coverage |
|---|---|
| Unit tests | Monetary arithmetic, rounding, dates, variation and category totals |
| Database tests | Constraints, migrations, source selection and history |
| Service tests | Publication, revisions, rollover, Actual changes and audit |
| HTTP tests | Authentication, permissions, CSRF and form validation |
| Migration tests | Synthetic Excel workbooks, invalid formulas, duplicates and atomicity |
| Environment tests | Separate credentials, databases, reset protection and sample loading |
| Recovery tests | Backup integrity, restoration and financial reconciliation |
| Regression tests | Previously accepted functionality |

All automated tests must use synthetic records and disposable databases.

### 8.2 Essential financial test cases

| Scenario | Expected outcome |
|---|---|
| $500 expense budget, $120 Actual | +$380 favourable |
| $500 income budget, $450 Actual | −$50 unfavourable |
| $100 and $200 child categories | $300 parent |
| Original $200 revised to $250 | Both preserved |
| $100 rollover increased by 10% | $110 |
| Historical $150 and manual $120 | Exactly one source counted |
| Delete and restore $120 | Original total recovered |
| Invalid 29/02/2027 | Rejected |
| Valid 29/02/2028 | Accepted |
| Missing imported amount | Flagged |
| December expenditure | Included in annual total |
| Calculation exceeding integer range | Rejected safely |

Additional tests will cover half-cent rounding boundaries once the financial policies are approved.

### 8.3 Development quality checks

During implementation, each completed milestone should undergo the applicable checks.

```bash
gofmt -l .
go build ./...
go test ./...
go test -race ./...
go vet ./...
~/go/bin/staticcheck ./...
```

These application checks have not been run because no Go application or module exists.

### 8.4 User acceptance testing

The UAT workbook contains four worksheets, **Start here**, **Test cases**, **Sample budget** and **Defects**. Its recorded status at assessment was as follows.

| Status | Count |
|---|---:|
| Total cases | 31 |
| Passed | 0 |
| Failed | 0 |
| Blocked | 0 |
| Not run | 31 |

All 31 cases map to the proposed milestones. When workbook changes are approved, supplement the cases with explicit iPhone testing, rounding boundaries, recovery of retained workbooks and category-history regression tests.

### 8.5 Release gates

1. Complete automated testing.
2. Resolve financial and security defects.
3. Deploy the candidate build to TEST.
4. Complete relevant UAT and regression cases.
5. Record defects and retest corrections.
6. Obtain user acceptance.
7. Take a verified SQLite-consistent LIVE safety backup where an existing LIVE database is present.
8. Obtain explicit LIVE deployment approval.
9. Deploy the approved build and migrations.
10. Verify operation and retain the recovery path.

Destructive isolation testing must use disposable LIVE-configured instances containing synthetic sentinel data.

## 9. Risks and recommendations

| Priority | Risk | Recommendation |
|---|---|---|
| **Critical** | Git repository state cannot currently be verified | Resolve visibility before implementation |
| **Critical** | Spreadsheet contingency differs from proposed rules | Obtain an explicit financial policy decision |
| **High** | Private workbook resides inside the project | Establish Git exclusions before staging anything |
| **High** | Historical inputs in the example are blank | Obtain a populated approved example for final migration acceptance |
| **High** | Historical records can be changed through SQL | Consider protective triggers |
| **High** | Foreign keys disabled on fresh connections | Enforce and verify connection configuration |
| **High** | Replacement operations can circumvent trigger protections | Enable recursive triggers and prohibit protected-row replacement |
| **High** | Category restructuring could alter historical totals | Enforce historical category restrictions |
| **High** | TEST reset could affect the wrong database | Enforce filesystem, environment and application safeguards |
| **Medium** | Workbook formulas contain errors | Recalculate from monthly source figures and report differences |
| **Medium** | Browser and service configuration remains unverified | Include deployment and device testing in acceptance |
| **Medium** | Toolchain and dependency compatibility | Review and pin supported versions before development |

### Overall readiness

| Area | Status |
|---|---|
| Development environment | Suitable, subject to Git verification |
| Stage 1 documentation | Substantially complete |
| Financial rules | Clarification required |
| Database foundation | Successfully validated with identified gaps |
| Excel migration design | Suitable for planning, populated source required for final reconciliation |
| Architecture | Recommended |
| Milestone planning | Complete |
| Implementation authorisation | Awaiting approval |
| LIVE deployment | Not authorised |

## 10. Decisions requiring your approval

You can replace *Pending* below with your decision or reply in chat using the decision numbers. Recommendations are proposals. All eight decisions remain open.

### Decision 1 — Contingency calculation

| Option | Behaviour |
|---|---|
| A | Keep the existing spreadsheet behaviour. Exclude Travel and Capital Expenses, calculate annually and distribute evenly across the months. |
| **B — Recommended** | Include all expense categories, calculate 10% monthly and sum the monthly reserves. |
| C | Exclude Travel and Capital Expenses, calculate 10% monthly and sum the monthly reserves. |

**Your response** — B

### Decision 2 — Contingency rounding

**Recommendation.** For monthly calculations, round half-up to the nearest cent for each monthly reserve and sum those reserves for the year. If you select option A above, please specify how any remaining cents should be distributed across months.

**Your response** — Proceed with recommendation

### Decision 3 — Refunds and reversals

**Recommendation.** Apply a documented negative Actual to the original category in the month the refund occurs. Preserve the original purchase month unchanged.

**Your response** — Proceed with recommendation

### Decision 4 — Workbook interpretation

| Question | Your response |
|---|---|
| Does `10` represent calendar year 2010 or another designation? | `10` represents 2010 |
| Is the supplied workbook intentionally a cleared example? | yes |
| Should the 29 expense and five income category names form the starting category list? | yes |
| Should missing imported amounts always require explicit resolution before publication? | yes |

### Decision 5 — Budget rollover

**Recommendation.** Apply percentage adjustments to both income and expense categories, consistent with UAT-018. Round each adjusted monthly leaf amount half-up to cents.

**Your response** — proceed with recommendation

### Decision 6 — Database safeguards

**Recommendation.** Preserve migration 001 unchanged and authorise preparation of a separate migration 002 proposal covering historical immutability, duplicate imports and publication safeguards. The SQL changes would be presented separately for review before application.

**Your response** — proceed with recommendation

### Decision 7 — Architecture

The following components make up the proposed architecture.

- Go standard-library HTTP server and HTML templates.
- SQLite with `database/sql` and `mattn/go-sqlite3`.
- Argon2id password hashing.
- Excelize for workbook migration.
- Minimal JavaScript with optional HTMX.
- Separate TEST and LIVE instances.
- Manual SQLite-consistent recovery from Stage 1.

**Your response** — agreed

### Decision 8 — Development sequence

The proposed 15-milestone Stage 1 plan begins with M01 after Git repository status has been confirmed. Please indicate whether you approve the sequence and whether you authorise starting M01.

**Your response** — Git repository status is now confirmed and configured. I approve the sequence and authorize starting M01

### Final recommendation

The supplied database provides a sound foundation, and the existing spreadsheet offers a useful reference for the interface and migration process. The most important outstanding decision is how to calculate contingency. It affects household budget totals and should be settled before financial code is written.

The contingency is 10% of total expenses only applies to cashflow budgetting only. 

**Planning and assessment are complete. Implementation awaits explicit authorisation. LIVE deployment requires separate approval.**
