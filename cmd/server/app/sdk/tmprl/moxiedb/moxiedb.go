// Package moxiedb stores Moxie catalog and job metadata. It never owns snapshot files.
package moxiedb

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
)

var (
	ErrNotFound = errors.New("moxiedb: not found")
	ErrConflict = errors.New("moxiedb: conflict")
)

// DB owns a concurrency-safe connection pool. Open does not install or migrate schema.
type DB struct{ sql *sql.DB }

// Open connects using a PostgreSQL URL, DSN, or host:port with query options.
// Address shorthand uses postgres/moxiedb, the supplied password, and disabled
// TLS unless sslmode is explicitly supplied. Full URLs and DSNs ignore password.
func Open(ctx context.Context, connection, password string) (*DB, error) {
	if strings.TrimSpace(connection) == "" {
		return nil, errors.New("moxiedb: invalid connection configuration")
	}
	address, query, _ := strings.Cut(connection, "?")
	if _, _, err := net.SplitHostPort(address); err == nil {
		if password == "" {
			return nil, errors.New("moxiedb: host:port requires a database password")
		}
		options, err := url.ParseQuery(query)
		if err != nil {
			return nil, errors.New("moxiedb: invalid connection configuration")
		}
		if !options.Has("sslmode") {
			options.Set("sslmode", "disable")
		}
		databaseURL := url.URL{
			Scheme: "postgres", User: url.UserPassword("postgres", password),
			Host: address, Path: "/moxiedb", RawQuery: options.Encode(),
		}
		connection = databaseURL.String()
	}
	config, err := pgx.ParseConfig(connection)
	if err != nil {
		// Parse errors can quote the original DSN, including its credentials.
		return nil, errors.New("moxiedb: invalid connection configuration")
	}
	db := stdlib.OpenDB(*config)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping moxiedb: %w", err)
	}
	return &DB{sql: db}, nil
}

func (db *DB) Close() error { return db.sql.Close() }

// IsUnavailable identifies connection failures without treating schema, query,
// or constraint errors as outages. It does not retry SQL or replay transactions.
func IsUnavailable(err error) bool {
	if errors.Is(err, driver.ErrBadConn) {
		return true
	}
	if _, ok := errors.AsType[*net.OpError](err); ok {
		return true
	}
	if _, ok := errors.AsType[*pgconn.ConnectError](err); ok {
		return true
	}
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok {
		return strings.HasPrefix(pg.Code, "08") || pg.Code == "57P01" || pg.Code == "57P02" || pg.Code == "57P03" || pg.Code == "53300"
	}
	return false
}

func dbError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch pg.Code {
		case "23505", "23503", "23514", "40001", "40P01":
			return fmt.Errorf("%w: %s", ErrConflict, pg.ConstraintName)
		}
	}
	return err
}

type scanner interface{ Scan(...any) error }
