// Package database opens and migrates the local Family Budget SQLite file.
package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	"github.com/AndrewESmith99/Family-Budget/migrations"
	"github.com/mattn/go-sqlite3"
)

const driverName = "family-budget-sqlite3"
const connectionOptions = "_foreign_keys=on&_recursive_triggers=on&_busy_timeout=5000"

func init() {
	sql.Register(driverName, &sqlite3.SQLiteDriver{ConnectHook: checkConnection})
}

// SQLite settings are per connection, including replacements in the pool.
func checkConnection(conn *sqlite3.SQLiteConn) error {
	rows, err := conn.Query(`SELECT foreign_keys AND recursive_triggers AND json_valid('{}')
		FROM pragma_foreign_keys, pragma_recursive_triggers`, nil)
	if err != nil {
		return err
	}
	defer rows.Close()
	var result [1]driver.Value
	if err := rows.Next(result[:]); err != nil {
		return err
	}
	if result[0] != int64(1) {
		return errors.New("SQLite requires foreign keys, recursive triggers and JSON support")
	}
	return nil
}

// Open requires a current database. Only Migrate may create or upgrade it.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	db, err := connect(path)
	if err != nil {
		return nil, err
	}
	if err := checkSchema(ctx, db, migrations.Scripts(), false); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func connect(path string) (*sql.DB, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("database must be a regular file")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	uri := url.URL{
		Scheme:   "file",
		Path:     absolute,
		RawQuery: "mode=rw&" + connectionOptions,
	}
	db, err := sql.Open(driverName, uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// Migrate uses an existing protected directory and never truncates a file.
func Migrate(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err == nil {
		if err := file.Close(); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrExist) {
		return err
	}
	db, err := connect(path)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := checkSchema(ctx, db, migrations.Scripts(), true); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}
	return nil
}
