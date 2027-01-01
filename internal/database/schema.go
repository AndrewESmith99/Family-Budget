package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Pin one connection because the supplied SQL includes BEGIN and COMMIT.
// A failed statement can leave its transaction open on that connection.
func checkSchema(ctx context.Context, db *sql.DB, scripts []string, migrate bool) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	version, err := currentVersion(ctx, conn)
	if err != nil {
		return err
	}
	if version > len(scripts) {
		return fmt.Errorf("database version %d is newer than supported version %d", version, len(scripts))
	}
	if !migrate && version < len(scripts) {
		return fmt.Errorf("database version %d requires migration to %d", version, len(scripts))
	}
	if version > 0 {
		if err := verifySchema(ctx, conn, scripts[:version]); err != nil {
			return err
		}
	}
	for i := version; i < len(scripts); i++ {
		if _, err := conn.ExecContext(ctx, scripts[i]); err != nil {
			// The caller's context may have expired while executing the SQL.
			_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
			return fmt.Errorf("migration %03d: %w", i+1, err)
		}
		got, err := currentVersion(ctx, conn)
		if err != nil {
			return err
		}
		if got != i+1 {
			return fmt.Errorf("migration %03d recorded unexpected version %d", i+1, got)
		}
	}
	return nil
}

func currentVersion(ctx context.Context, conn *sql.Conn) (int, error) {
	var objects, history int
	err := conn.QueryRowContext(ctx, `SELECT count(*),
		count(*) FILTER (WHERE type='table' AND name='schema_migrations')
		FROM sqlite_schema`).Scan(&objects, &history)
	if err != nil {
		return 0, err
	}
	if objects == 0 {
		var marked bool
		err := conn.QueryRowContext(ctx, `SELECT application_id != 0 OR user_version != 0
			FROM pragma_application_id, pragma_user_version`).Scan(&marked)
		if err != nil {
			return 0, err
		}
		if marked {
			return 0, errors.New("unrecognised database metadata")
		}
		return 0, nil
	}
	if history == 0 {
		return 0, errors.New("unrecognised database without migration history")
	}

	var count, first, last int
	err = conn.QueryRowContext(ctx, `SELECT count(*), coalesce(min(version),0),
		coalesce(max(version),0) FROM schema_migrations`).Scan(&count, &first, &last)
	if err != nil {
		return 0, err
	}
	if first != 1 || count != last {
		return 0, errors.New("missing or non-sequential migration history")
	}
	return last, nil
}

// Compare definitions against the approved scripts in an isolated in-memory
// database. A version row alone cannot detect missing or changed triggers.
func verifySchema(ctx context.Context, conn *sql.Conn, scripts []string) error {
	ref, err := sql.Open(driverName, ":memory:?"+connectionOptions)
	if err != nil {
		return err
	}
	defer ref.Close()
	ref.SetMaxOpenConns(1)
	for _, script := range scripts {
		if _, err := ref.ExecContext(ctx, script); err != nil {
			return fmt.Errorf("build reference schema: %w", err)
		}
	}
	const query = `SELECT json_group_array(sql) FROM (
		SELECT sql FROM sqlite_schema
		WHERE sql IS NOT NULL AND name NOT GLOB 'sqlite_*' ORDER BY type, name
	)`
	var want, got string
	if err := ref.QueryRowContext(ctx, query).Scan(&want); err != nil {
		return err
	}
	if err := conn.QueryRowContext(ctx, query).Scan(&got); err != nil {
		return err
	}
	if got != want {
		return errors.New("database schema differs from its recorded migrations")
	}
	return nil
}
