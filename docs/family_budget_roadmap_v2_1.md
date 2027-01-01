family budget roadmap v2

# Family Budget — Staged development roadmap

**Version 2.1 \| 1 January 2027 \| Six-stage roadmap approved**

Each stage requires a detailed design, versioned migration, automated tests, user acceptance and a recoverable release. No later-stage feature is required to finish Stage 1.

| Stage              | Scope                                                                                                                                                                         | Release acceptance                                                                                                                                |
|--------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|---------------------------------------------------------------------------------------------------------------------------------------------------|
| 1 — Core budgeting | Login, years, categories, monthly Budget/Actual/Variation, rollover, revisions, contingency, manual entries, basic historical Excel migration, responsive UI                  | Monthly and annual figures reconcile to approved source; original budgets preserved; manual entries counted once; secure deployment works         |
| 2 — Accounts       | Bank/card accounts, opening/running balances, CSV profiles, supplier rules, splits, transfers, refunds, duplicate review, search, reconciliation, historical ledger migration | Card payment and internal transfer do not double-count; split totals match; reconciliation locks; historical summaries replaced only after review |
| 3 — Planning       | Recurring and one-off planned items, matching, monthly projections, daily cash flow, 30/60/90/180/365-day horizons, thresholds                                                | Matched plans counted once; forecast lows and threshold dates correct                                                                             |
| 4 — Analysis       | Custom dashboard, charts, year comparison, advanced filters, manual XLSX/CSV/PDF reports, themes                                                                              | Filtered totals agree with ledger and budget; layout preferences persist                                                                          |
| 5 — Operations     | Daily local/external backups, retention, notifications, web/CLI restore, diagnostics, manual SQLite maintenance, installer, update/rollback                                   | Restore drill succeeds; failures alert; update rollback tested; both installation paths documented                                                |
| 6 — Refinement     | Attachments, online-only PWA, Home Screen, mobile optimisation, performance and usability                                                                                     | Authenticated attachments included in recovery bundles; no offline financial cache; mobile acceptance tests pass                                  |

## Foundations from Stage 1

Go, SQLite, versioned migrations, integer cents, authentication, audit, automated tests, Git, systemd, Tailscale, basic manual consistent backups and minimal deployment instructions. Full automated installer and backup UI remain Stage 5. Existing Proxmox backups supplement, not replace, SQLite-consistent copies.

## Release gates and dependencies

Stages are sequential by default. Before each stage, approve its detailed specification and migration, test upgrade on a copy of the prior database, take a consistent safety backup, run regression tests and obtain user acceptance. Do not deploy with unresolved financial discrepancies. Stage 2 must preserve Stage 1 manual entries and explicitly match or replace overlapping historical summaries; no automatic conversion into bank transactions. Stage 3 depends on reliable account balances. Stage 4 depends on stable financial reporting. Stage 6 extends Stage 5 recovery bundles to include attachments.

## Scope control

New features go into the master specification and a named future stage, not the current release without explicit approval. Exclusions from the master remain exclusions. Stage 1 design is a review draft; roadmap approval is not approval to start coding. No delivery dates or effort estimates have been assumed.

## Test and live environments — approved Stage 1 addition

Maintain separate TEST and LIVE instances of the same application, initially in the same Debian LXC if resources permit. Each has its own systemd service, port, private HTTPS URL, database, session secrets, credentials and storage directory. Use separate restricted service users and filesystem permissions so TEST cannot write LIVE data. Environment identity is protected deployment configuration, not a web preference. TEST displays a permanent prominent banner on every screen; LIVE is clearly identified. Never copy real data into TEST by default.

TEST supports creating a blank budget, loading deterministic fictitious sample data and importing a workbook copy using the normal migration workflow. Sample data must not overwrite existing records silently. A test-only reset requires explicit confirmation, clears only TEST data and restores a clean initial state. The server must refuse reset and sample-data operations in LIVE, including direct requests. Validate the target database and environment before destructive operations; record reset outcome in a separate operational log. Provide instructions for initial administrator setup after reset.

Use the companion Stage 1 UAT workbook to record release version, test results, defects and approval. Before every live release: run automated tests, deploy to TEST, exercise new and regression cases, resolve financial/security defects, obtain user acceptance, take a SQLite-consistent live backup and deploy the approved build with migrations. Verify live smoke tests and retain a recovery path. Automated backups and full administration remain Stage 5. Both environments use the same versioned schema; no new financial tables are required.

Stage 1 release gate now includes test/live isolation, repeatable sample/reset workflow and completed UAT. Every later stage must pass its own UAT plus relevant regression tests in TEST before LIVE deployment.

Family Budget • Design documentation • 1 January 2027
