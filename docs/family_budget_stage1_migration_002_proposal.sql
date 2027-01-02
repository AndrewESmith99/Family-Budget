-- Family Budget Stage 1 / proposed migration 002
-- REVIEW ONLY. Do not execute or embed until explicitly approved.
-- Requires the Stage 1 migration 001 schema and SQLite 3.37+.
-- Amounts remain integer AUD cents. This proposal does not alter migration 001.

BEGIN IMMEDIATE;

-- Preserve imported evidence. Source mode changes affect the monthly_actual
-- view; they do not rewrite or remove these rows.
CREATE TRIGGER historical_actuals_no_update
BEFORE UPDATE ON historical_actuals
BEGIN
    SELECT RAISE(ABORT, 'Historical actual evidence is immutable');
END;

CREATE TRIGGER historical_actuals_no_delete
BEFORE DELETE ON historical_actuals
BEGIN
    SELECT RAISE(ABORT, 'Historical actual evidence is immutable');
END;

CREATE TRIGGER historical_variations_no_update
BEFORE UPDATE ON historical_variations
BEGIN
    SELECT RAISE(ABORT, 'Historical variation evidence is immutable');
END;

CREATE TRIGGER historical_variations_no_delete
BEFORE DELETE ON historical_variations
BEGIN
    SELECT RAISE(ABORT, 'Historical variation evidence is immutable');
END;

-- A committed workbook is identified by its lowercase SHA-256 digest. The
-- service must store lowercase hexadecimal digests; failed/cancelled/staged
-- previews may reuse a digest.
CREATE TRIGGER migration_committed_sha256_canonical_insert
BEFORE INSERT ON migration_runs
WHEN NEW.status = 'committed'
 AND (length(NEW.sha256) <> 64 OR NEW.sha256 GLOB '*[^0-9a-f]*')
BEGIN
    SELECT RAISE(ABORT, 'Committed migration requires lowercase SHA-256');
END;

CREATE TRIGGER migration_committed_sha256_canonical_update
BEFORE UPDATE OF sha256, status ON migration_runs
WHEN NEW.status = 'committed'
 AND (length(NEW.sha256) <> 64 OR NEW.sha256 GLOB '*[^0-9a-f]*')
BEGIN
    SELECT RAISE(ABORT, 'Committed migration requires lowercase SHA-256');
END;

CREATE UNIQUE INDEX migration_committed_sha256
ON migration_runs(sha256)
WHERE status = 'committed';

-- A version must be created as a draft. Before publishing, require the next
-- sequential revision and twelve monthly amounts for every represented
-- category. The application service also checks the complete expected leaf
-- category set, which cannot be derived from budget_amounts alone.
CREATE TRIGGER budget_version_insert_draft_only
BEFORE INSERT ON budget_versions
WHEN NEW.status <> 'draft'
BEGIN
    SELECT RAISE(ABORT, 'Budget versions must start as drafts');
END;

CREATE TRIGGER budget_version_publish_checks
BEFORE UPDATE OF status ON budget_versions
WHEN OLD.status = 'draft' AND NEW.status = 'published'
BEGIN
    SELECT CASE
        WHEN NEW.revision <> coalesce((
            SELECT max(revision) + 1
            FROM budget_versions
            WHERE year = NEW.year AND status = 'published'
        ), 0)
        THEN RAISE(ABORT, 'Budget revision is not the next published revision')
    END;

    SELECT CASE
        WHEN NOT EXISTS (
            SELECT 1 FROM budget_amounts WHERE version_id = NEW.id
        )
        THEN RAISE(ABORT, 'Budget publication requires amounts')
    END;

    SELECT CASE
        WHEN EXISTS (
            SELECT category_id
            FROM budget_amounts
            WHERE version_id = NEW.id
            GROUP BY category_id
            HAVING count(DISTINCT month) <> 12
        )
        THEN RAISE(ABORT, 'Every budget category requires twelve months')
    END;
END;

INSERT INTO schema_migrations(version) VALUES (2);

COMMIT;
