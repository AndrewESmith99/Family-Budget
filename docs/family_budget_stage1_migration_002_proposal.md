# Family Budget — Stage 1 migration 002 proposal

**Approved for implementation.** The user approved [Decision 6](family_budget_stage1_assessment_and_plan_v2_1.md#decision-6--database-safeguards)
on 02/01/2027. [Migration 001](../migrations/family_budget_stage1_001.sql)
remains unchanged. The reviewed safeguards are now in the executable
[migration 002](../migrations/family_budget_stage1_002.sql); the separate
[proposal SQL](family_budget_stage1_migration_002_proposal.sql) remains as the
review record. No TEST or LIVE deployment database has been migrated by this
change.

## Proposed database protections

| Area | Proposed change | Acceptance check with synthetic data |
|---|---|---|
| Historical evidence | Add triggers to reject updates and deletes on `historical_actuals` and `historical_variations`. Preserve the source rows when switching to manual mode. | Attempt to edit, delete and replace each kind of evidence. Verify the original values, source references and run IDs remain intact. |
| Duplicate imports | Require a canonical lowercase SHA-256 when committing and add a unique partial index on `migration_runs.sha256` for rows where `status = 'committed'`. | Two previews can coexist. Committing the second identical workbook fails and leaves no additional financial rows. Failed or cancelled attempts permit a retry. |
| Publication sequence | Require new versions to start as drafts. On publication, require revision 0 for the first publication and the next sequential revision thereafter. | Reject direct published inserts, skipped revisions and stale publication attempts. Preserve prior snapshots. |
| Publication completeness | At publication, reject a snapshot with fewer than 12 distinct months for any category it contains. Check the full expected leaf set in the same service transaction. | Reject a missing December cell and a missing entire required category. Accept an explicit zero. |

## Boundaries and trade-offs

- The monthly primary key and month range in 001 already prevent duplicate and
  out-of-range months. A count alone cannot detect a completely omitted category.
  Define which archived or newly introduced categories belong in a revision
  before finalising the publication check. Preserve earlier published budgets.
- A unique hash catches identical files. Different workbooks covering the same
  year and cells still require mapping review and overlap checks.
- Before applying this migration, preflight existing committed hashes for
  lowercase 64-character hexadecimal form and duplicates. Any conflict must
  stop the upgrade for explicit resolution; do not rewrite historic records.
- Enable and verify foreign keys and recursive triggers on every SQLite
  connection. Avoid replacement operations on protected records. These settings
  belong in the connection setup and cannot be guaranteed by a migration alone.
- Create historical amounts, source selections and audit events atomically.
  Block manual posting to a historical cell until the user previews and confirms
  the switch. Keep the original historical evidence available.

## Validation before adoption

1. Check for duplicate committed hashes and incomplete or out-of-sequence
   published revisions. Stop on conflicts and report them without rewriting records.
2. Test a fresh installation and an upgrade from a disposable 001 database
   containing synthetic published revisions, audit events and import evidence.
3. Run the rejection and success cases above, including a forced transaction
   failure. Compare row identifiers, audit history and financial totals before
   and after the upgrade.
4. Verify SQLite integrity and foreign keys, then exercise backup and restore
   on a separate disposable copy. Follow the Stage 1 release gates for any
   subsequent deployment.
