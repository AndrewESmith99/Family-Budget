-- Family Budget Stage 1 / migration 001 / 2027-01-01
-- SQLite 3.37+; enable foreign keys on EVERY connection.
-- Run once against a new database. Amounts are integer AUD cents.
PRAGMA foreign_keys=ON;
BEGIN IMMEDIATE;
CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP) STRICT;
CREATE TABLE app_user(id INTEGER PRIMARY KEY CHECK(id=1), username TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL) STRICT;
CREATE TABLE sessions(token_hash TEXT PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES app_user(id), expires_at TEXT NOT NULL) STRICT;
CREATE TABLE app_settings(key TEXT PRIMARY KEY, value_json TEXT NOT NULL CHECK(json_valid(value_json))) STRICT;
CREATE TABLE financial_years(year INTEGER PRIMARY KEY CHECK(year BETWEEN 1900 AND 2200)) STRICT;
CREATE TABLE categories(id INTEGER PRIMARY KEY, parent_id INTEGER REFERENCES categories(id), kind TEXT NOT NULL CHECK(kind IN ('income','expense')), name TEXT NOT NULL CHECK(length(trim(name))>0), display_order INTEGER NOT NULL DEFAULT 0, archived_at TEXT, CHECK(parent_id IS NULL OR parent_id<>id)) STRICT;
CREATE UNIQUE INDEX category_name ON categories(kind,coalesce(parent_id,0),name COLLATE NOCASE);
CREATE TABLE migration_runs(id INTEGER PRIMARY KEY, filename TEXT NOT NULL, sha256 TEXT NOT NULL, status TEXT NOT NULL CHECK(status IN ('staged','committed','cancelled','failed')), report_json TEXT CHECK(report_json IS NULL OR json_valid(report_json)), created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP) STRICT;
CREATE TABLE budget_versions(id INTEGER PRIMARY KEY, year INTEGER NOT NULL REFERENCES financial_years(year), revision INTEGER NOT NULL CHECK(revision>=0), status TEXT NOT NULL DEFAULT 'draft' CHECK(status IN ('draft','published')), reason TEXT NOT NULL CHECK(length(trim(reason))>0), contingency_bps INTEGER NOT NULL DEFAULT 1000 CHECK(contingency_bps=1000), created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, UNIQUE(year,revision)) STRICT;
CREATE TABLE budget_amounts(version_id INTEGER NOT NULL REFERENCES budget_versions(id), category_id INTEGER NOT NULL REFERENCES categories(id), month INTEGER NOT NULL CHECK(month BETWEEN 1 AND 12), cents INTEGER NOT NULL CHECK(cents>=0), migration_run_id INTEGER REFERENCES migration_runs(id), source_cell TEXT, PRIMARY KEY(version_id,category_id,month)) STRICT;
CREATE TABLE manual_actuals(id INTEGER PRIMARY KEY, entry_date TEXT NOT NULL CHECK(length(entry_date)=10 AND date(entry_date,'+0 days') IS entry_date), year INTEGER GENERATED ALWAYS AS (CAST(substr(entry_date,1,4) AS INTEGER)) STORED REFERENCES financial_years(year), month INTEGER GENERATED ALWAYS AS (CAST(substr(entry_date,6,2) AS INTEGER)) STORED, category_id INTEGER NOT NULL REFERENCES categories(id), cents INTEGER NOT NULL CHECK(cents<>0), description TEXT NOT NULL, deleted_at TEXT, deleted_reason TEXT, created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, CHECK(deleted_at IS NULL OR length(trim(coalesce(deleted_reason,'')))>0)) STRICT;
CREATE INDEX manual_period ON manual_actuals(year,month,category_id) WHERE deleted_at IS NULL;
CREATE TABLE historical_actuals(year INTEGER NOT NULL REFERENCES financial_years(year), month INTEGER NOT NULL CHECK(month BETWEEN 1 AND 12), category_id INTEGER NOT NULL REFERENCES categories(id), cents INTEGER NOT NULL, migration_run_id INTEGER NOT NULL REFERENCES migration_runs(id), source_sheet TEXT NOT NULL, source_cell TEXT NOT NULL, PRIMARY KEY(year,month,category_id)) STRICT;
CREATE TABLE historical_variations(year INTEGER NOT NULL REFERENCES financial_years(year), month INTEGER NOT NULL CHECK(month BETWEEN 1 AND 12), category_id INTEGER NOT NULL REFERENCES categories(id), cents INTEGER NOT NULL, migration_run_id INTEGER NOT NULL REFERENCES migration_runs(id), source_sheet TEXT NOT NULL, source_cell TEXT NOT NULL, PRIMARY KEY(year,month,category_id)) STRICT;
CREATE TABLE actual_source(year INTEGER NOT NULL REFERENCES financial_years(year), month INTEGER NOT NULL CHECK(month BETWEEN 1 AND 12), category_id INTEGER NOT NULL REFERENCES categories(id), mode TEXT NOT NULL CHECK(mode IN ('historical','manual')), PRIMARY KEY(year,month,category_id)) STRICT;
CREATE TABLE audit_events(id INTEGER PRIMARY KEY, user_id INTEGER REFERENCES app_user(id), action TEXT NOT NULL, entity_type TEXT NOT NULL, entity_id TEXT NOT NULL, before_json TEXT CHECK(before_json IS NULL OR json_valid(before_json)), after_json TEXT CHECK(after_json IS NULL OR json_valid(after_json)), reason TEXT, occurred_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP) STRICT;
CREATE INDEX audit_entity ON audit_events(entity_type,entity_id,occurred_at);
CREATE TRIGGER audit_no_update BEFORE UPDATE ON audit_events BEGIN SELECT RAISE(ABORT,'Audit append only'); END;
CREATE TRIGGER audit_no_delete BEFORE DELETE ON audit_events BEGIN SELECT RAISE(ABORT,'Audit append only'); END;
CREATE TRIGGER version_no_update BEFORE UPDATE ON budget_versions WHEN OLD.status='published' BEGIN SELECT RAISE(ABORT,'Published budget immutable'); END;
CREATE TRIGGER version_no_delete BEFORE DELETE ON budget_versions WHEN OLD.status='published' BEGIN SELECT RAISE(ABORT,'Published budget immutable'); END;
CREATE TRIGGER amount_no_insert BEFORE INSERT ON budget_amounts WHEN (SELECT status FROM budget_versions WHERE id=NEW.version_id)='published' BEGIN SELECT RAISE(ABORT,'Published budget immutable'); END;
CREATE TRIGGER amount_no_update BEFORE UPDATE ON budget_amounts WHEN EXISTS(SELECT 1 FROM budget_versions WHERE id IN (OLD.version_id,NEW.version_id) AND status='published') BEGIN SELECT RAISE(ABORT,'Published budget immutable'); END;
CREATE TRIGGER amount_no_delete BEFORE DELETE ON budget_amounts WHEN (SELECT status FROM budget_versions WHERE id=OLD.version_id)='published' BEGIN SELECT RAISE(ABORT,'Published budget immutable'); END;
CREATE TRIGGER manual_no_delete BEFORE DELETE ON manual_actuals BEGIN SELECT RAISE(ABORT,'Use soft deletion'); END;
CREATE VIEW current_budget AS SELECT * FROM budget_versions b WHERE status='published' AND revision=(SELECT max(revision) FROM budget_versions WHERE year=b.year AND status='published');
CREATE VIEW monthly_actual AS
 SELECT h.year,h.month,h.category_id,h.cents FROM historical_actuals h JOIN actual_source s USING(year,month,category_id) WHERE s.mode='historical'
 UNION ALL
 SELECT m.year,m.month,m.category_id,sum(m.cents) FROM manual_actuals m LEFT JOIN actual_source s USING(year,month,category_id) WHERE m.deleted_at IS NULL AND coalesce(s.mode,'manual')='manual' GROUP BY m.year,m.month,m.category_id;
INSERT INTO schema_migrations(version) VALUES(1);
COMMIT;
