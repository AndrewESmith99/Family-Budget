family budget master v2

# Family Budget — Detailed Application Specification and Database Design

**Version:** 2.0 staged master · **Date:** 1 January 2027  
**Source:** `BudgetForAndrew.xlsx`, plus decisions confirmed in the requirements discussion.  
**Status:** Six-stage roadmap approved; detailed stage designs require review. Not a working application.  
**Companions:** Staged roadmap, Stage 1 detailed specification and Stage 1 SQL migration. The full v1 schema is historical design material, not the initial migration.

## 1. Executive summary

Replace the Excel-based family budget with a single-user Go web application in a Debian LXC on Proxmox. It will use a SQLite database, a responsive online-only Progressive Web App, Australian dollars, Australian dates (DD/MM/YYYY), and **calendar years (1 January–31 December)**. Home-network access and remote access over a **private Tailscale VPN** are required. Financial data stays on the server; the PWA will not provide offline financial editing.

**Design priorities:** accounting correctness, traceable source data, reconciliation, recovery, maintainability, and a familiar monthly budget/actual/variation grid.

## 2. Workbook assessment and source fidelity

The source workbook contains exactly five sheets: `Budget 10`, `Actual 10`, `Variation 10`, `Visa Worksheet`, and `Bank Worksheet`. The first three share January–December columns and category rows. Examples of source categories include Electricity, Gas, Telephone, & Net, Rates, Water Rates, Dentist, Pharmacy, Medical, Optical, Health Insurance and Haircuts. The Visa and Bank worksheets have category totals and balance/reconciliation-style information.

**Important migration caveats:** The suffix `10` is **not independently verified as a calendar year**; the migration wizard must show a year-mapping preview rather than silently assuming 2010. Prior workbook inspection identified formula/reference anomalies and some annual ranges that may omit December. Workbook formulas are evidence of the legacy workflow, not authoritative accounting rules. Imported figures must be compared with original cell references and exceptions reported. No source workbook will be modified.

The user requested **all available historical years**. This particular uploaded file visibly provides only the five sheets named above; the wizard will import every year that can be reliably identified from it and flag any missing or ambiguous year rather than inventing additional historical years.

## 3. Confirmed scope and explicit exclusions

| Area                | Required behaviour                                                                                                                             |
|---------------------|------------------------------------------------------------------------------------------------------------------------------------------------|
| Annual budget       | January–December income/expense categories, subcategories, original and revised budgets, annual and monthly totals                             |
| Rollover            | Copy unchanged; copy with a percentage adjustment; or create blank budget with retained category structure                                     |
| Revisions           | Immediate effect on save; immutable original baseline; revision history with before/after and reason; no approval workflow                     |
| Contingency         | Additional reserve equal to **10% of budgeted expenditure**, not an Actual expense; show separately in cash-flow planning                      |
| Accounts            | Any number of bank and credit-card accounts; manually entered dated opening balances; inclusion toggle for household bank totals               |
| Balances            | Bank and credit-card running balances; credit-card liability; net household position = included bank balances minus card liabilities           |
| Reconciliation      | Per-account statement balance comparison; pending/disputed amounts; documented adjustments; lock completed periods; explicit audited reopening |
| Transactions        | Imported/manual entries, split category allocations, supplier mapping, linked refunds, matched internal transfers, soft deletion and recovery  |
| Imported provenance | Imported date, amount, description and reference remain immutable; corrections use documented replacements/adjustments                         |
| Duplicates          | Check manual and imported entries; review uncertain matches; never silently delete                                                             |
| Forecast            | Monthly budget projection **and** daily account forecast; selectable 30/60/90/180/365 days, default 90                                         |
| Planned entries     | Recurring and one-off expected transactions remain outside Actual until matched or confirmed                                                   |
| Alerts              | Per-bank-account minimum forecast balance and optional combined household threshold; backup failures via dashboard and configurable email      |
| Dashboard           | Comprehensive, rearrangeable and hideable widgets; sensible defaults                                                                           |
| Charts              | Interactive budget/actual, category, income/expense, balance, forecast and year-on-year charts                                                 |
| Reports             | Manual Excel, CSV and PDF exports with date/account/category filters; no scheduled financial report emails                                     |
| Search              | Cross-account advanced transaction filtering and export of filtered results                                                                    |
| Attachments         | Multiple PDF/JPEG/PNG/HEIC receipts and invoices per transaction; secure storage and backup                                                    |
| Appearance          | Light, dark and automatic device-following themes                                                                                              |
| Access              | One full-access login; responsive PWA; Tailscale remote access; no offline financial data editing                                              |
| Operations          | Daily local and external backups, configurable retention, downloads, web and CLI restores with validation/safety backup                        |
| Updates             | Manually initiated with safety backup and rollback; automatic service startup and crash restart                                                |
| Admin               | Web settings, diagnostic health/log download and manual-only SQLite integrity checks/optimisation/statistics                                   |
| Installation        | Automated Debian LXC installation script **and** detailed manual installation documentation in implementation deliverables                     |

**Explicitly excluded:** OCR and receipt data extraction; free-text transaction notes; category overspending alerts; scheduled emailed financial reports; multi-user roles; automatic application updates; scheduled SQLite maintenance; offline financial editing.

## 4. User interface and navigation

1.  **Dashboard:** included bank total, excluded account balances separately, card liabilities, net household position, monthly budget remaining, budget/actual graph, upcoming commitments, minimum-balance warnings, reconciliation and backup health. Widgets can be reordered, hidden and restored; reset layout.
2.  **Year selector:** every imported/created calendar year; Budget, Actual, Variation views retain consistent category ordering.
3.  **Budget:** category tree, 12 monthly columns, annual totals, editable amounts, original/current revision switch, revision timeline, rollover preview and confirmation.
4.  **Actual:** monthly transaction-derived allocations, historical summary figures where necessary, drill-down to underlying transactions; never count source summary and transaction-derived data twice.
5.  **Variation:** expense favourable = budget − actual; income favourable = actual − budget. Allow original or current revised budget as comparison baseline.
6.  **Accounts:** any number of bank/card accounts; register with running balances, search, imports, split editor, linked transfers/refunds, reconciliation, opening balance and inclusion settings.
7.  **Planned & recurring:** rule editor, occurrence calendar, one-off plans, variable/skip/confirm/match flows, forecasts.
8.  **Reports:** preview and manual export to XLSX, CSV, PDF; filtered transaction exports.
9.  **Settings/Admin:** supplier/category rules, CSV profiles, backups, restore, alert email, theme, dashboard, security, diagnostics and manual maintenance.

Responsive design should support desktop, iPad landscape/portrait, and narrow iPhone screens. Wide monthly grids should scroll horizontally with sticky category headings rather than silently hiding months. Accessible labels, keyboard navigation, contrast and touch targets are acceptance requirements.

## 5. Financial model and calculations

**Money:** integer cents in SQLite; never binary floating-point for persisted money. Currency AUD only. Dates persisted ISO YYYY-MM-DD, shown DD/MM/YYYY. Timestamp events UTC. The application must validate dates and calendar-month boundaries.

**Account-specific ledger signs:** For a **bank account**, positive ledger delta increases the asset balance and negative reduces it. For a **credit card**, positive delta increases the **outstanding liability** (purchase, fee, interest) and negative reduces it (payment, refund). Thus a \$200 card purchase has a **+20,000 cent card delta**, while a \$200 bank purchase has a **−20,000 cent bank delta**. The reporting expense magnitude is positive \$200 in either case. This avoids the common error of treating credit-card liability as a bank asset.

**Running balance:** `opening balance + sum(active ledger deltas up to transaction)` ordered by effective date, then stable statement order/reference where available, then internal ID. Backdated corrections recompute all later balances. Credit-card running balance is outstanding liability, not available credit. The application must distinguish posted/cleared and pending amounts when comparing to a statement.

**Household position:** `sum(included bank balances) − sum(outstanding balances of credit cards included in household liability reporting)`. Default includes all cards; this card-inclusion treatment must be made explicit in settings if exceptions are ever needed. Excluded bank balances remain separately visible. A transfer across the included/excluded boundary changes the included subtotal but is still not income/expense.

**Expense recognition:** transaction/purchase date determines Actual month, including Visa purchases. Card settlement is a transfer between bank and card ledgers; it changes balances but does not create another expense. Bank and card fees and interest are categorised expenses.

**Splits:** one immutable source transaction may have multiple allocations; allocation magnitudes must equal the absolute source amount before classification is final. Category totals derive from allocations, not source transaction totals. Linked full/partial refunds reduce original-category spending **in the refund's transaction month**, retaining both transactions and original dates.

**Internal transfers:** link both sides when available; automatic matching may propose but not assume uncertain matches. Transfer legs affect account balances, not Actual income/expenditure. Credit-card payments are a special case of this rule.

**Contingency:** `round(10% × budgeted expenditure)` per defined aggregation policy; store the basis points with each budget version, preserve original and revised values. Contingency is a reserve shown separately, never a transaction or Actual expense. To prevent rounding discrepancies, define whether the 10% is rounded monthly or on annual aggregate before implementation; proposed default is monthly rounding to cents and annual sum of months.

**Budget versions:** revision 0 is original baseline; each save creates a new immutable full-year snapshot or equivalent logically immutable revision. New versions take effect immediately. Rollover does not modify prior years. Category archival does not rewrite historical classifications.

**Forecast:** daily forecast starts with latest reliable confirmed account balance and adds upcoming planned occurrences and dated one-off items. Confirmed actuals replace expected occurrences rather than being counted twice. Provide forecast date range choices 30, 60, 90 (default), 180, 365 days. Monthly projection is budget-driven and separately shows contingency reserve; daily forecast is event-driven and should not subtract the same budget expense again. Display projected lows and threshold breach dates for each bank account and optional combined included-bank threshold. **No category overspending alerts.**

## 6. Imports, categorisation and migration

**CSV profiles:** multiple named profiles per account; column mapping, header rows, encoding, transaction/posted date formats, debit/credit columns or signed amount, sign convention, reference, balance and description. Upload → staging preview → validation → supplier rule matching → duplicate/transfer/refund suggestions → user corrections/exclusions → atomic commit. Import history and SHA-256 hashes retained. Identical files are warned/blocked from accidental repeat import; different files with repeated rows require review.

**Supplier matching precedence:** account-specific rule, then shared rule; exact match ahead of substring at the same scope/priority. Ambiguous matches require review. Manual per-transaction categorisation overrides supplier defaults without changing rules. Multiple rules per account are allowed. No silent auto-categorisation on ambiguous matches.

**Migration:** import all identifiable historical years; import category structure, monthly budgets, actual and variation figures, bank/card transaction-level data where present, and separately uploaded historical CSV statements. Preview source sheet/cell and year mapping, create opening balances, identify broken formulas and conflicting totals, validate each year's monthly and annual totals, produce an exception report, and preserve the source file. Historical summary actuals remain separate from ledger-derived actuals; a defined source-of-truth precedence prevents overlap. Variation history is preserved as source evidence, while new variation is recomputed from budget and actual.

## 7. Reconciliation, immutability and audit

Each account reconciliation stores statement date/balance, calculated cleared balance, documented pending/disputed items and any manual adjustment. The discrepancy must be **zero after authorised documented adjustments** before completion; never silently force a match. Completion locks covered transactions and category allocations. Reopening requires explicit reason, timestamp and audit event; only then can covered financial data be changed. Original statement balances and imported financial fields remain unchanged. Financial corrections create linked replacement/adjustment records with reason and audit trail. Soft deletion excludes a record from active reporting but retains it for recovery and import duplicate checks.

The audit log records material changes with timestamp, user (single account), entity, old/new values and reason where required. Never log passwords, tokens, raw attachments or secrets.

## 8. Data architecture and SQLite schema

**Proposed stack:** Go standard `net/http`, HTML templates with optional HTMX for partial updates, SQLite with explicit migrations, a systemd service, and Caddy or comparable HTTPS reverse proxy. Tailscale provides private remote network access. Go backend handles all accounting calculations and validates transactional invariants. Single process is sufficient for initial household deployment; SQLite is not exposed on the network.

The historical full-scope v1 SQL proposal defines 36 tables. The following groups describe the target architecture, not the initial database. Stage 1 uses its own smaller migration. Major groups:

| Domain                | Main tables                                                                                                                                     |
|-----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------|
| Identity/settings     | `app_user`, `sessions`, `app_settings`, `dashboard_preferences`                                                                                 |
| Categories/budgets    | `categories`, `financial_years`, `budget_versions`, `budget_amounts`, `budget_parameters`                                                       |
| Accounts/transactions | `accounts`, `account_balance_snapshots`, `transactions`, `transaction_allocations`, `transfer_links`, `refund_links`, `transaction_corrections` |
| Supplier matching     | `suppliers`, `supplier_match_rules`, `supplier_category_rules`                                                                                  |
| Imports               | `csv_profiles`, `import_batches`, `import_staging_rows`                                                                                         |
| Forecasting           | `recurring_rules`, `planned_occurrences`                                                                                                        |
| Reconciliation        | `reconciliations`, `reconciliation_items`, `reconciliation_adjustments`                                                                         |
| Documents/history     | `attachments`, `historical_monthly_actuals`, `historical_variations`, `migration_runs`                                                          |
| Operations            | `backup_runs`, `restore_runs`, `email_alert_events`, `audit_events`, `schema_migrations`                                                        |

**Key relationships:** `account 1→many transactions`; `transaction 1→many allocations`; `category 1→many allocations`; `budget version 1→many monthly budget amounts`; `import batch 1→many staged rows/transactions`; `reconciliation many↔many transactions`; `transaction 1→many attachments`; `recurring rule 1→many planned occurrences`. Category hierarchy is self-referential.

**Invariants requiring Go service transactions:** split allocations sum exactly; category kind matches transaction; category hierarchy is acyclic; linked transfer legs are economically balanced; refunds do not exceed eligible original purchase amounts without explicit exception; completed reconciliation locks are enforced across related records; confirmed planned occurrences do not double-count; and historical summary rows do not overlap detailed actuals. The SQL includes selected guard triggers, **not** a complete replacement for service-level validation.

**Schema review items before production:** add effective audit hooks for all material write paths; determine whether partial reconciliation periods require stronger uniqueness constraints; verify transfer/card inclusion semantics; implement schema migrations for future versions; define exact forecast handling of pending card settlements; and validate external-storage attachment recovery. SQL syntax was tested, but application integration and accounting tests are still outstanding.

## 9. Security, PWA and deployment

One full-access user, salted modern password hash (Argon2id preferred), session expiry, login rate limiting, CSRF protection, secure and HttpOnly cookies, strict input validation and parameterised SQL. HTTPS is required for PWA features; configure HTTPS over Tailscale (e.g. Tailscale certificate or trusted reverse-proxy TLS). No public router port-forwarding. Local access must also use a trusted HTTPS hostname if full PWA behaviour is desired. PWA may cache static assets, but **never cache sensitive financial data for offline viewing/editing**. Uploads are MIME-validated, size-limited, stored outside the public document root, and served only after authentication.

**Debian LXC:** dedicated unprivileged service account; SQLite and attachments on persistent volumes; systemd `Restart=on-failure`; Proxmox container `Start at boot`; restrictive file permissions, firewall, health checks. Deliver both an automated installation script and a documented manual installation path **during implementation**. Do not assume the script already exists.

**Updates:** manually initiated only. Before update: validated backup of DB, attachments and config, preserve prior executable, run migration compatibility checks, verify health; rollback both binary and compatible database state on failure. No unattended app upgrades.

## 10. Backup, restore and operations

Daily consistent SQLite online backups to **local and external storage**, with independently configurable retention, checksums, attachment/config inclusion, backup status and manual downloads. Use SQLite backup API or `VACUUM INTO`, not unsafe copying of a live database. Backups must be complete recovery bundles, not database-only files when attachments exist. Dashboard alerts and optional configurable SMTP emails report failures and stale destinations; no scheduled financial reports.

**Restore via web or CLI:** select backup → verify checksum, manifest, schema and attachment completeness → explicit confirmation → create safety backup of current state → quiesce writes → restore atomically → validate integrity → restart/revoke sessions → audit. If validation or safety backup fails, abort without overwriting current data.

**Admin:** health, version, uptime, storage, DB size, import errors, backup status, background jobs and logs downloadable with sensitive data redacted. Manual-only integrity check, optimisation and statistics, with confirmations/safety backup for disruptive operations. No automatic database maintenance schedule.

## 11. Reporting and exports

Reports include Budget, Actual, Variation, income/expense, category spending, all account transaction registers with running balances, reconciliation summaries, cash-flow forecasts and year comparisons. Filters: calendar year, date range, account(s), category/subcategory and transaction status/type. Export manually to formatted XLSX, machine-readable CSV and printable PDF; filtered transaction search exports use the same formats. Escape CSV spreadsheet-formula prefixes, and never expose raw secrets in exports.

## 12. API/routes (illustrative, subject to implementation)

\| Route \| Purpose \| \|---\|---\| \| `GET /` \| Dashboard \| \| `GET /years/{year}/{budget|actual|variation}` \| Monthly grids \| \| `POST /years/{year}/rollover` \| Preview/confirm new-year budget \| \| `POST /budgets/{year}/revisions` \| Save audited revision \| \| `GET /accounts/{id}/transactions` \| Register, running balances, filters \| \| `POST /accounts/{id}/imports/preview` \| Stage CSV and detect issues \| \| `POST /imports/{id}/commit` \| Commit reviewed import atomically \| \| `POST /transactions/{id}/allocations` \| Update split allocations \| \| `POST /transfers/match` \| Confirm transfer pair \| \| `POST /reconciliations/{id}/complete` \| Validate and lock \| \| `POST /reconciliations/{id}/reopen` \| Audited unlock \| \| `GET /reports/export` \| Manual XLSX/CSV/PDF download \| \| `POST /admin/backups` \| Manual backup \| \| `POST /admin/restores` \| Validated restore with safety backup \| \| `POST /admin/database/check` \| Manual integrity check \|

All state-changing requests require authentication, CSRF protection, validation, atomic database transactions and audit events.

## 13. Acceptance tests

| Test                                                        | Expected result                                                                   |
|-------------------------------------------------------------|-----------------------------------------------------------------------------------|
| Visa purchase on 28 January; card paid 15 February          | Expense in January exactly once; February payment is transfer only                |
| \$150 bank purchase split \$120 groceries/\$30 household    | One \$150 ledger entry; two category allocations summing to \$150                 |
| Bank-to-bank \$1,000 transfer                               | Both running balances change; net household income/expense remains zero           |
| Credit card purchase \$200 then refund \$50 next month      | Card liability reflects both; next month original expense category decreases \$50 |
| Duplicate CSV and manual transaction                        | Warning/review; no silent deletion or duplicate posting                           |
| Imported source amount edited                               | Database rejects direct change; documented correction path required               |
| Reconciled transaction deletion                             | Blocked until explicit audited reconciliation reopening                           |
| 10% contingency on \$5,000 budget expense                   | \$500 separate reserve; Actual expense unchanged                                  |
| Original budget \$200 revised to \$250                      | Both preserved; original/revised variance selectable; audit entry present         |
| Forecast expected \$120 bill matched to imported \$120 bill | Forecast replaces expected with confirmed; Actual counted once                    |
| Forecast crosses account minimum                            | Dashboard identifies account, amount and date; no category overspend warning      |
| Backup restore missing attachment                           | Validation fails before current data is overwritten                               |
| Proxmox reboot or Go crash                                  | Container/service starts or restarts automatically                                |
| iPad PWA disconnected                                       | No offline financial editing or cached private records                            |
| All historical workbook years                               | Only source-supported years imported; ambiguous year mappings flagged             |
| Manual XLSX/CSV/PDF export                                  | Correct filters and figures; no scheduled report email                            |

## 14. Approved implementation roadmap

Each stage requires a detailed design, versioned migration, automated tests, user acceptance and a recoverable release. No later-stage feature is required to finish Stage 1.

| Stage              | Scope                                                                                                                                                                         | Release acceptance                                                                                                                                |
|--------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|---------------------------------------------------------------------------------------------------------------------------------------------------|
| 1 — Core budgeting | Login, years, categories, monthly Budget/Actual/Variation, rollover, revisions, contingency, manual entries, basic historical Excel migration, responsive UI                  | Monthly and annual figures reconcile to approved source; original budgets preserved; manual entries counted once; secure deployment works         |
| 2 — Accounts       | Bank/card accounts, opening/running balances, CSV profiles, supplier rules, splits, transfers, refunds, duplicate review, search, reconciliation, historical ledger migration | Card payment and internal transfer do not double-count; split totals match; reconciliation locks; historical summaries replaced only after review |
| 3 — Planning       | Recurring and one-off planned items, matching, monthly projections, daily cash flow, 30/60/90/180/365-day horizons, thresholds                                                | Matched plans counted once; forecast lows and threshold dates correct                                                                             |
| 4 — Analysis       | Custom dashboard, charts, year comparison, advanced filters, manual XLSX/CSV/PDF reports, themes                                                                              | Filtered totals agree with ledger and budget; layout preferences persist                                                                          |
| 5 — Operations     | Daily local/external backups, retention, notifications, web/CLI restore, diagnostics, manual SQLite maintenance, installer, update/rollback                                   | Restore drill succeeds; failures alert; update rollback tested; both installation paths documented                                                |
| 6 — Refinement     | Attachments, online-only PWA, Home Screen, mobile optimisation, performance and usability                                                                                     | Authenticated attachments included in recovery bundles; no offline financial cache; mobile acceptance tests pass                                  |

## 15. Outstanding design decisions

Confirm workbook year mapping and ambiguous source lines before import; obtain representative CSVs before Stage 2; confirm backup mounts and SMTP before Stage 5. The monthly contingency rounding and refund-month policy are design recommendations, not new user confirmations.

## Test and live environments — approved Stage 1 addition

Maintain separate TEST and LIVE instances of the same application, initially in the same Debian LXC if resources permit. Each has its own systemd service, port, private HTTPS URL, database, session secrets, credentials and storage directory. Use separate restricted service users and filesystem permissions so TEST cannot write LIVE data. Environment identity is protected deployment configuration, not a web preference. TEST displays a permanent prominent banner on every screen; LIVE is clearly identified. Never copy real data into TEST by default.

TEST supports creating a blank budget, loading deterministic fictitious sample data and importing a workbook copy using the normal migration workflow. Sample data must not overwrite existing records silently. A test-only reset requires explicit confirmation, clears only TEST data and restores a clean initial state. The server must refuse reset and sample-data operations in LIVE, including direct requests. Validate the target database and environment before destructive operations; record reset outcome in a separate operational log. Provide instructions for initial administrator setup after reset.

Use the companion Stage 1 UAT workbook to record release version, test results, defects and approval. Before every live release: run automated tests, deploy to TEST, exercise new and regression cases, resolve financial/security defects, obtain user acceptance, take a SQLite-consistent live backup and deploy the approved build with migrations. Verify live smoke tests and retain a recovery path. Automated backups and full administration remain Stage 5. Both environments use the same versioned schema; no new financial tables are required.

Family Budget • Design documentation • 1 January 2027
