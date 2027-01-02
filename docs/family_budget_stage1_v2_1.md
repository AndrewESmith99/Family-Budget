family budget stage1 v2

# Family Budget — Stage 1 detailed specification

**Version 2.1 \| 1 January 2027 \| Design for review**

## 1. Release objective and boundaries

Replace the monthly Budget, Actual and Variation spreadsheet workflow with a secure single-user browser application. Stage 1 does not replace the Visa and Bank registers: continue using those externally until Stage 2. No account balances, CSV import, reconciliation, forecasts, advanced reports, automatic backup UI, attachments or PWA installation in this release.

## 2. Architecture and deployment

Go net/http, server-rendered HTML templates, optional HTMX, SQLite 3.37+ with STRICT tables and JSON support. One process per environment on Debian LXC, dedicated service user, protected database directory, systemd restart on failure, Proxmox start at boot, private Tailscale HTTPS access. No public exposure. Use parameterised SQL, Argon2id password hashing, hashed session tokens, secure HttpOnly SameSite cookies, CSRF protection, login rate limiting, session expiry, no default password. Basic manual installation/run instructions and consistent backup/restore procedure are required; full installer and automated operations are Stage 5. Git and versioned migrations from day one. No implementation code is delivered by this design.

## 3. Screens and workflows

| Screen     | Behaviour                                                                                                       |
|------------|-----------------------------------------------------------------------------------------------------------------|
| Login      | Initial administrator setup through protected local command; login/logout, change password, expiry              |
| Year home  | Select/create calendar year; simple income, expense and surplus totals; links to three grids                    |
| Categories | Create, order, archive categories and subcategories; prevent cycles and mixed income/expense branches           |
| Budget     | Jan–Dec and annual total, editable leaf values, parent rollups, original/current selector, revision history     |
| Rollover   | Select source year and original/current baseline, unchanged/percentage/blank, preview, confirm                  |
| Actual     | Monthly grid, drill down to manual entries or imported source cell; add/edit/soft-delete/restore manual entries |
| Variation  | Select original/current baseline; favourable signs, monthly and annual totals                                   |
| Migration  | Upload workbook, map year and categories, preview monthly figures and exceptions, confirm atomic import         |
| Settings   | Web-based ordinary preferences, password/session controls; sensitive configuration protected on Debian          |

Responsive grids scroll horizontally with sticky category labels; accessible keyboard and touch controls; AUD and DD/MM/YYYY. No advanced dashboard or theme selector until Stage 4.

## 4. Financial rules

Store integer cents, parse decimal input without binary floating point. Income and expense budget amounts are positive magnitudes; manual actual amounts are positive normally, negative only for documented reversals. No bank/card ledger in Stage 1. Enter purchases on purchase date, not card payment date; exclude transfers and card repayments from manual actuals. Refunds reduce original category in refund month (proposed policy); linked ledger refunds deferred. Actuals use either historical summary or manual entries per year/month/category, never both. Parent totals aggregate leaf categories only. Expense variation = budget minus actual; income variation = actual minus budget. Surplus = income minus expense; reserve-adjusted surplus = surplus minus contingency. Contingency = 10% of monthly budgeted expense, rounded half-up to cents, annual reserve sum of months (proposed rounding policy). Reserve never enters Actual. Zero budget/actual cells display zero; missing imported values must be flagged, not silently assumed zero.

## 5. Budget lifecycle

Create year and revision 0 as draft, populate all leaf-month values (zero allowed), validate and publish atomically. Published revisions are immutable. Editing clones the latest published snapshot into a new draft; save publishes next sequential revision with reason and audit. Discard abandoned drafts safely. Reject stale concurrent edits. Rollover creates a new year without changing the source; percentage adjustment uses decimal arithmetic and half-up cent rounding, preview before commit. Archive categories rather than delete; prohibit changing kind or parent of categories used by published budgets or actuals in Stage 1 to preserve history. New categories can be added and budgeted in a new revision. No approval workflow.

## 6. Historical migration

Source: BudgetForAndrew.xlsx, five worksheets Budget 10, Actual 10, Variation 10, Visa Worksheet, Bank Worksheet. Import only monthly category values from first three in Stage 1; preserve original file securely with SHA-256, source cell and migration report. Confirm suffix 10 year explicitly. Map category hierarchy, distinguish detail from subtotal/formula rows, inspect missing/cached formula values and December totals, preview exceptions and compare monthly/annual totals. Preserve source variation as evidence but calculate displayed variation anew. Import all identifiable years from supplied workbooks; do not fabricate absent years. Stage 2 handles bank/card detail. Prevent duplicate workbook commit by hash and mapping review. Historical cells default to historical mode; prohibit manual entries in those cells until user explicitly switches to manual mode after previewing replacement totals. Preserve historical evidence and audit switch; never silently add manual and historical totals. Stage 2 will introduce ledger mode and explicit cutover/matching.

## 7. Database design

Companions: family_budget_stage1_001.sql and approved family_budget_stage1_002.sql. 14 tables, two views, indexes and selected triggers. Relationships: user→sessions/audit; year→budget versions→monthly amounts; categories self-reference and link to budget/actual rows; migration run→historical rows and imported budget cells; actual_source selects authority for each cell. current_budget selects latest published version; monthly_actual selects historical or manual totals. No future-stage tables. Migration 001 is for a new database, not an upgrade of the earlier full-scope SQL proposal. Migration 002 adds safeguards without changing table structures.

| Group      | Tables                                                                   |
|------------|--------------------------------------------------------------------------|
| Foundation | schema_migrations, app_user, sessions, app_settings, audit_events        |
| Budget     | financial_years, categories, budget_versions, budget_amounts             |
| Actual     | manual_actuals, historical_actuals, historical_variations, actual_source |
| Migration  | migration_runs                                                           |

Go service must enforce category acyclicity, leaf-only posting, immutable historical source rows, category archival restrictions, revision sequencing and completeness, source mode changes, valid dates and amounts, duplicate import review, audit in same transaction as every material change, and checked integer arithmetic. SQL triggers are partial safeguards, not complete accounting validation. Store source workbook outside public root; migration report records mapping and original file location. No passwords/tokens in audit. Soft deletion retains manual entries; edits and recovery audited with before/after and reason. Future migrations must preserve identifiers and history.

## 8. Routes and implementation sequence

GET /login, POST /login, POST /logout; GET /years/{year}/{budget\|actual\|variation}; POST /years, POST /years/{year}/rollover, POST /budgets/{year}/revisions; GET/POST /categories; POST /actuals and /actuals/{id}/edit\|delete\|restore; POST /migration/preview and /migration/{id}/commit; GET/POST /settings. All mutations authenticated, CSRF-protected, validated and transactional. Build foundation, category/year service, budget engine, actual/variation engine, migration, UI, deployment and acceptance tests in that order.

## 9. Acceptance criteria

| Test                                       | Expected result                                           |
|--------------------------------------------|-----------------------------------------------------------|
| Budget \$500 expense, actual \$120         | Favourable \$380; reserve \$50 separate                   |
| Income budget \$500, actual \$450          | Unfavourable \$50                                         |
| Original \$200 revised \$250               | Both selectable; published rows immutable                 |
| Parent with \$100 and \$200 children       | Parent \$300, no double counting                          |
| Rollover +10%                              | \$100 becomes \$110; prior year unchanged                 |
| Historical \$150 and manual \$120 overlap  | Only selected source counted; switch explicit and audited |
| Delete/restore manual \$120                | Active total changes and returns; audit retained          |
| Invalid date or category cycle             | Rejected; no partial writes                               |
| Workbook year ambiguous or formula missing | Preview flags issue; no silent import                     |
| Unauthenticated request / invalid CSRF     | Rejected; no financial data exposed                       |
| Restart and manual backup restore          | Service restarts; restored copy matches source totals     |
| iPad and desktop                           | All months accessible; no clipped controls                |

## 10. Review and release gate

Confirm workbook year and category mappings, proposed contingency rounding and refund month policy. Test SQL on a clean database and Go integration once built; compare imported figures against workbook; test manual backup and restore on a separate database; user accepts Stage 1 before Stage 2. SQL smoke testing is not application testing. No implementation has started.

## Test and live environments — approved Stage 1 addition

Maintain separate TEST and LIVE instances of the same application, initially in the same Debian LXC if resources permit. Each has its own systemd service, port, private HTTPS URL, database, session secrets, credentials and storage directory. Use separate restricted service users and filesystem permissions so TEST cannot write LIVE data. Environment identity is protected deployment configuration, not a web preference. TEST displays a permanent prominent banner on every screen; LIVE is clearly identified. Never copy real data into TEST by default.

TEST supports creating a blank budget, loading deterministic fictitious sample data and importing a workbook copy using the normal migration workflow. Sample data must not overwrite existing records silently. A test-only reset requires explicit confirmation, clears only TEST data and restores a clean initial state. The server must refuse reset and sample-data operations in LIVE, including direct requests. Validate the target database and environment before destructive operations; record reset outcome in a separate operational log. Provide instructions for initial administrator setup after reset.

Use the companion Stage 1 UAT workbook to record release version, test results, defects and approval. Before every live release: run automated tests, deploy to TEST, exercise new and regression cases, resolve financial/security defects, obtain user acceptance, take a SQLite-consistent live backup and deploy the approved build with migrations. Verify live smoke tests and retain a recovery path. Automated backups and full administration remain Stage 5. Both environments use the same versioned schema; no new financial tables are required.

### Sample fixture and acceptance

Use 2027 with January salary \$8,000; housing \$2,500; groceries \$1,200; utilities \$400; transport \$600; other \$800. January actuals respectively \$8,000, \$2,500, \$1,350, \$350, \$500 and \$700. Other months zero for this fixture. Expected budget expense \$5,500, actual expense \$5,400, favourable expense variation \$100, budget surplus \$2,500, actual surplus \$2,600, reserve \$550 and reserve-adjusted budget surplus \$1,950. Blank-budget creation must also work without loading the fixture. Verify isolation using a disposable LIVE-configured instance with synthetic sentinel data, never destructive testing on real LIVE. Test reset, sample loading, direct endpoint rejection, separate credentials and restart persistence. See family_budget_stage1_uat_v2_1.xlsx. Existing open financial policy decisions remain review items.

Family Budget • Design documentation • 1 January 2027
