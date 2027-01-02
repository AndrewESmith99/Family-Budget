# Family Budget Stage 1 — Manual backup and recovery

Stage 1 uses manual backups. It does not install a schedule or backup service.
Backups contain household financial data and must stay outside the Git checkout
in a directory readable only by the responsible administrator.

## Create a consistent backup set

Stop the relevant Family Budget service first so the database and imported
workbooks cannot change while the set is copied. Use the service unit selected
for that environment, such as `family-budget@test.service` or
`family-budget@live.service`.

Create a private, timestamped backup-set directory on protected backup storage.
The example below refuses to overwrite an existing database file. Set `source`
to the environment's `family-budget.sqlite3` and `destination` to the database
file inside the new backup-set directory.

```sh
python3 - <<'PY'
import os
import sqlite3

source = "/var/lib/family-budget-live/family-budget.sqlite3"
destination = "/protected-backups/family-budget-live-YYYYMMDD-HHMMSS/family-budget.sqlite3"

fd = os.open(destination, os.O_CREAT | os.O_EXCL | os.O_RDWR, 0o600)
os.close(fd)
src = None
dst = None
try:
    src = sqlite3.connect(f"file:{source}?mode=ro", uri=True)
    dst = sqlite3.connect(destination)
    src.backup(dst)
    integrity = dst.execute("PRAGMA integrity_check").fetchone()[0]
    foreign_keys = dst.execute("PRAGMA foreign_key_check").fetchall()
    if integrity != "ok" or foreign_keys:
        raise RuntimeError(f"backup validation failed: {integrity}; {foreign_keys}")
except Exception:
    if dst is not None:
        dst.close()
    if src is not None:
        src.close()
    os.unlink(destination)
    raise
finally:
    if dst is not None:
        dst.close()
    if src is not None:
        src.close()
os.chmod(destination, 0o600)
PY
```

Edit the two paths before running the command. SQLite's backup API creates a
consistent database copy. While the service is stopped, also copy the
environment's `migration-sources` directory beside the database backup if it
exists. It holds original imported workbooks named by their SHA-256 digest.
Preserve file permissions and keep the database and workbook copies together.
For TEST, the private `test-operations.log` may be copied with the same set.

Before restarting the service, confirm the backup file exists, has mode `0600`,
and passed both database checks. Record the backup date and the application
version alongside the protected backup set. Never place backups in the project
repository or copy LIVE financial data into TEST.

Check that each committed import still has its retained workbook in the copied
`migration-sources` directory and that its SHA-256 matches the database record:

```sh
python3 - <<'PY'
import hashlib
import pathlib
import sqlite3

backup = "/protected-backups/family-budget-live-YYYYMMDD-HHMMSS/family-budget.sqlite3"
sources = pathlib.Path("/protected-backups/family-budget-live-YYYYMMDD-HHMMSS/migration-sources")
db = sqlite3.connect(f"file:{backup}?mode=ro", uri=True)
try:
    for (digest,) in db.execute("SELECT sha256 FROM migration_runs WHERE status='committed'"):
        workbook = sources / (digest + ".xlsx")
        actual = hashlib.sha256(workbook.read_bytes()).hexdigest()
        if actual != digest:
            raise RuntimeError(f"source workbook verification failed: {workbook.name}")
finally:
    db.close()
PY
```

## Restore a backup

1. Stop the matching environment service and keep it stopped for the restore.
2. Create and validate a fresh safety backup of the current database first.
3. Check the selected backup's `PRAGMA integrity_check` and
   `PRAGMA foreign_key_check` results using the same Python procedure.
4. Copy the verified database to a temporary file in that environment's data
   directory, set it to mode `0600`, then rename it to `family-budget.sqlite3`.
   Restore the matching `migration-sources` directory to the same data
   directory when present. The files must be owned by that environment's
   service account. Investigate any SQLite sidecar files before replacing a
   database.
5. Start the same environment service. Confirm sign-in and compare its year,
   published budget, Actual and Variation totals with the recorded backup.
6. If validation fails, stop the service and restore the safety copy made in
   step 2. Keep both copies until the recovery has been reviewed.

Use a disposable copy to rehearse recovery. Do not test recovery by replacing
the real LIVE database. The versioned application migrations do not replace a
restore; test migrations on disposable copies before a release.
