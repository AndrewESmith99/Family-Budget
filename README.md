# Family Budget

Family Budget is a single-user household budgeting application for Australia.
Stage 1 covers calendar-year budgets, manual Actuals, Variation and historical
monthly Excel figures.

**M10 — Manual Actuals.** Enter monthly manual Actuals, edit with a reason,
soft-delete and restore entries. Historical-source months block manual entry.
No service has been deployed.

**M11 — Variation and annual summary.** View monthly and annual Budget, Actual,
favourable Variation, surplus, and 10% reserve totals against a selected
published budget revision. Category summaries include parent roll-ups and
expandable monthly detail. No service has been deployed.

**M12 — Excel migration preview.** Upload the 2010 example workbook to review
category mappings, source cells, missing monthly amounts, formula errors and
annual reconciliations. Preview data is not stored or imported.

**M13 — Atomic historical import and source selection.** A confirmed import
rechecks the workbook, preserves it in protected environment storage, publishes
the resolved original budget, and stores historical Actuals and Variation
evidence with audit records. It blocks incomplete values, unmapped categories,
duplicate workbooks and overlapping financial records. Historical Actuals can
be switched to manual mode after previewing both totals and giving a reason.
No service has been deployed.

**M14 — TEST management and isolation.** Provide a non-overwriting synthetic
sample, an explicit TEST-only reset command, separate process locks for serving
and maintenance, and a private TEST operations log. Direct reset requests are
rejected. No configured TEST or LIVE service has been changed.

**M15 — Release and recovery preparation.** Add a systemd template, a separate
explicitly confirmed LIVE schema-migration command and the manual SQLite
backup/restore runbook. The automated release checks pass, but no TEST service
has been provisioned and the 31-case browser UAT has not been run. LIVE remains
unauthorised.

## Check the configuration

Use Go 1.26 or a compatible newer version with CGO enabled and a C compiler.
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

| Profile | Local listener | Storage |
|---|---|---|
| TEST | `127.0.0.1:8081` | `/var/lib/family-budget-test` |
| LIVE | `127.0.0.1:8082` | `/var/lib/family-budget-live` |

The `check-config` command only reports the selection. Separate service
accounts, filesystem permissions, HTTPS hostnames and credentials still require
provisioning and UAT. Keep environment selection in protected deployment
configuration.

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
Migrations [001](migrations/family_budget_stage1_001.sql) and
[002](migrations/family_budget_stage1_002.sql) are embedded. Each owns its
transaction and records its version. Repeating the command checks the existing
schema without reapplying completed migrations to the file.

The driver enables and verifies foreign keys, recursive triggers and JSON
support on each connection. The pool permits one open connection per database.
Existing object definitions are compared with a reference schema built in
memory. Unrecognised, altered or newer schemas stop the command. If validation
fails, preserve the file and investigate the mismatch before retrying.

## Set up access in TEST

These instructions are for a provisioned TEST instance. Keep the database and
deployment configuration accessible only to the TEST service account. Run the
local setup command as that account after migration. Replace `USERNAME` with
the desired login name.

```sh
FAMILY_BUDGET_ENV=TEST ./bin/family-budget create-admin USERNAME
```

Enter the password twice at the hidden terminal prompts. Passwords must be
15–256 characters. There is no default password, web registration or command
line password option. Repeating setup cannot replace an existing administrator.
Use the same command after a future confirmed TEST reset restores a blank database.

### TEST sample and reset

The **Years** page shows a TEST-only button to load the documented synthetic
2027 sample. It creates a published January budget and fictitious Actuals. The
loader refuses to run when the database already contains financial records.
For a stopped TEST service, the command form is also available:

```sh
FAMILY_BUDGET_ENV=TEST ./bin/family-budget test-sample --confirm TEST
```

Reset is CLI-only. Stop the TEST service first; the shared process lock refuses
maintenance while a server is running. Then run this as the TEST service user:

```sh
FAMILY_BUDGET_ENV=TEST ./bin/family-budget test-reset --confirm TEST
```

The command validates the existing TEST schema, prepares and checks a clean
replacement database, atomically replaces only the TEST database, and removes
preserved TEST migration workbooks. It writes start and outcome records to the
private `test-operations.log` in the TEST data directory. The reset removes the
administrator, so run `create-admin` again before starting the service. LIVE
reset is rejected, and `/test/reset` is not an application endpoint.

Provide these settings through protected service configuration outside Git.

| Setting | TEST value |
|---|---|
| `FAMILY_BUDGET_ENV` | `TEST` |
| `FAMILY_BUDGET_ORIGIN` | The exact external HTTPS origin, for example `https://budget-test.example`, without a trailing slash |
| `FAMILY_BUDGET_SESSION_KEY` | A secret generated once per environment with `openssl rand -hex 32`. Keep it private and stable across restarts. Rotating it invalidates outstanding sessions. |

Run `./bin/family-budget serve` with those settings. The TEST listener is
`127.0.0.1:8081`. Configure a private Tailscale HTTPS reverse proxy on the
same host. Preserve the external Host header, overwrite `X-Forwarded-Proto`
with `https` on HTTPS requests and restrict access to trusted clients.
Use distinct TEST and LIVE hostnames, service users, databases and secrets.
Do not publish the listener or expose the proxy to the public internet.
Plain HTTP browser access is rejected.

`deploy/family-budget@.service` is a systemd template for separate `test` and
`live` instances. Provision the matching `family-budget-test` and
`family-budget-live` service accounts, install the unit, and create private
`/etc/family-budget/test.env` and `live.env` files. Each file must set the exact
environment (`TEST` or `LIVE`), its own HTTPS origin and a unique 32-byte
session key. Protect both files with mode `0600`. The unit runs as the matching
service account and gives it a private state directory.

For the authorised TEST instance on this LXC, `deploy/provision-test.sh`
provisions the TEST account, installs a reviewed binary and the unit, generates
the protected TEST session key, migrates the blank TEST database, starts the
service and adds a tailnet-only HTTPS listener on port `8443`. Run it as root
from the repository root with the node's exact Tailscale HTTPS origin and an
absolute path to the candidate binary, for example:

```sh
deploy/provision-test.sh https://<tailscale-node>.<tailnet>.ts.net:8443 /absolute/path/to/family-budget
```

The script verifies that the origin matches this online Tailscale node and
refuses to replace existing TEST paths or an existing route on port `8443`.
It leaves existing HTTPS routes and LIVE untouched. After it starts TEST, use
the printed `runuser` command to create the administrator interactively; the
password is entered at the terminal and is not stored in the environment file.

Migrate TEST with `FAMILY_BUDGET_ENV=TEST ./bin/family-budget migrate` before
starting the TEST unit. LIVE schema migration is a separate explicit command:
`FAMILY_BUDGET_ENV=LIVE ./bin/family-budget migrate-live --confirm LIVE`.
It only updates the database schema. Use it only after a reviewed release,
verified backup and explicit LIVE approval; it does not start or deploy a
service.

Visit `/login` through that private origin. The private pages and login forms
require cookies. Use **Account** at `/settings` to change your password.
Changing the password requires the current password and revokes all sessions.

### Authentication defaults

- Passwords use a unique random salt and Argon2id with 19 MiB of memory,
  two iterations and one lane. See the [OWASP password storage guidance](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html).
- Five failed password checks in a rolling minute temporarily block further
  attempts across the single account. A successful check clears the failure
  count. The limiter is process-local and resets on restart.
- Sessions expire eight hours after sign-in, with no sliding extension.
  SQLite stores keyed digests of random session tokens. The browser receives
  a Secure, HttpOnly, SameSite=Strict host-only cookie.
- POST forms require an action-specific CSRF token tied to the login nonce
  or current session. Responses use `Cache-Control: no-store`.
- Account creation, sign-in, sign-out and password changes record audit
  events in the transaction that changes the account or session. Passwords,
  hashes and session tokens are excluded from those events.

Run `go test ./internal/auth ./internal/httpserver ./cmd/family-budget` for
the automated access checks. UAT-004 and UAT-005 still require a manual browser
check through the private TEST proxy before release.

## Calendar years and categories

On **Years** (`/` or `/years`), enter a year from 1900 to 2200. Each year
runs from 1 January to 31 December and starts with an empty original budget
draft (revision 0). The new year opens after creation. The home page defaults
to the newest year. Select another year to view its date range.

When the category list is empty, **Use the 34 workbook categories** is
selected by default. Clear it to start with a blank list. The starter list
uses the 29 expense and five income names from the cleared workbook, in
worksheet order within each type, with surrounding spaces trimmed. All start
at the top level. The application reads no workbook or amounts during setup.

On **Categories** (`/categories`), changes apply across all years.

- Choose a parent of the same type to add a subcategory. Sibling names must
  be unique within each type, ignoring case and including archived names.
  Lower display numbers appear first, with ties in creation order.
- Only active categories with no children can receive new amounts. Archived
  children still count as children. Move or archive active children before
  archiving their parent. Archiving keeps historical amounts and their totals.
- **Owner decision for M07** — Archiving is blocked if any saved draft has
  a non-zero amount for the category. The message identifies the first
  affected year. Set the amounts to zero and save each affected draft.
  Confirming the archive removes this category's zero entries from every
  draft and records each removal in the same transaction. Published budgets
  and Actuals retain their records.
- **Owner decision for M06** — Keep a used leaf intact. Choose **Edit** on
  that category, then **create a separate parent**. Enter a new name and
  save it, then add children under the new category. The form copies the
  original type, parent and display order. Existing amounts stay where they are.
- The application blocks adding children to a used leaf and moving or
  reclassifying it or its ancestors. This covers published budgets and Actuals.
  As a safeguard it also covers saved draft amounts, soft-deleted entries,
  historical variations and source selections. Renaming or reordering an
  active category retains its identifier and is audited.

## Original budget

1. On **Years**, select the year and choose **Open original budget**.
   The grid at `/years/2027/budget`, for example, covers January to December
   2027. Scroll across for later months and the annual column.
2. Enter AUD amounts for each active leaf category. New manual budget rows
   start at a visible `0.00`. Leave that value for months with no allocation.
   Blank fields, negatives and fractions of a cent are rejected. Add at least
   one active leaf before saving. Parent rows are calculated automatically.
3. Choose **Save draft and review** to store all twelve months and refresh
   totals. Until then, totals show the last saved values. You can leave and
   return to the saved draft. Choose **Edit draft** to make further changes.
4. Check monthly and annual income, expenses and surplus. The cash-flow
   reserve is shown separately. Choose **Publish original budget** only
   when the figures are final. This locks revision 0 and records the reason
   `Original budget`. The year now opens in read-only mode.

Saving and publishing are separate transactions. The server compares the
reviewed version, category hierarchy and amounts against the database in each
write transaction. If another tab has changed them, reload and review the
latest figures before resubmitting. Publication checks the full active leaf
set and all twelve months again. A category added later appears in open drafts
and must be saved before publication. Published grids show only their stored
categories and ancestors, including archived entries. Names and display order
follow the shared category list.

### Budget revisions

Select a published version from the links above the grid. To revise the
latest published snapshot, enter a reason and choose **Create revision**.
The complete year is copied into the next sequential draft. Change amounts,
save and review them, then publish. Each published version remains selectable
and immutable. Only one draft may be open for a year. An abandoned draft can
be discarded, with its deletion recorded in the audit history. Revision
reasons are required and limited to 500 characters.

### Roll a budget into a new year

Choose **Rollover** from the year home. Select a published year and revision,
enter a different unused target year, and choose **Copy unchanged**, **Apply
percentage**, or **Blank amounts**. Percentage changes apply independently
to every monthly income and expense leaf amount using exact decimal
arithmetic, rounded half-up to cents. The preview shows category count and
annual income and expenses. Confirm to create the target year and revision 0
draft with its amounts in one transaction. The source stays unchanged.
Duplicate targets and percentage decreases greater than 100% are rejected.

## Manual Actuals

Open **Actuals** from a year's budget screen and select a month. Enter the
purchase date, amount and description for an active leaf category. Dates accept
DD/MM/YYYY or YYYY-MM-DD and must belong to the selected month. Amounts use
AUD cents. Negative reversals require a reason. Edit, delete and restore
actions each require a reason and retain an audit record. Deletes are soft
deletes, so restoring an entry returns it to the monthly total. A historical
source month is read-only until a reviewed source-switch workflow is available.

Run go test ./internal/actuals ./internal/httpserver for Actual lifecycle and
form checks. These tests use disposable databases with synthetic values.


Run `go test ./internal/budget ./internal/categories ./internal/httpserver`
for setup, hierarchy, budget and form checks. Tests use synthetic data,
including the January 2027 acceptance figures. Manual UAT-006 to UAT-009 and
UAT-020 still require a provisioned TEST instance and browser checks.

## Audit and transaction handling

Use [`audit.Change`](internal/audit/audit.go) for material application writes.
Perform all reads and writes for one logical change through the supplied
`audit.Tx`. Using the database pool inside the callback would wait for the
single connection already held by the transaction.

Return an event with a stable entity ID and action after checking that the
expected record changed. Use `audit.Changes` for a group of related writes,
returning one event per entity. The year, original draft and optional starter
categories commit together with their audit events. A callback error, empty
event list, invalid event, failed insert or skipped insert rolls back the
whole change. SQLite supplies the UTC timestamp. Use the event ID to
distinguish events recorded within the same second.

- The four account events accept only the action and fixed administrator
  identity. The helper rejects credentials, session records and extra payloads.
- Financial snapshots accept selected scalar fields, including exact integer
  cents. An absent snapshot is SQL NULL. A cleared field can be JSON null.
  Manual edits, soft deletions and restorations require both snapshots and a
  reason. Publishing a budget requires the published status and a reason.
- Build snapshots explicitly. Never pass request bodies, passwords, tokens,
  hashes or secrets in any field, including free-text reasons and descriptions.
  The field checks cannot recognise secrets typed into ordinary text.

Run `go test ./internal/audit ./internal/auth` for transaction and history
checks. The financial tests use disposable synthetic rows. Manual checks
UAT-012, UAT-013 and UAT-016 depend on the Actual and revision screens.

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

## Manual backup and recovery

Follow the [Stage 1 manual backup and recovery procedure](docs/manual_backup_recovery.md)
before a LIVE migration or release. It uses Python's standard SQLite backup API,
validates integrity and foreign keys, and keeps imported source workbooks with
their database. Automated backups remain a Stage 5 feature.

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
