package database

import (
	"context"
	"crypto/rand"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/google/uuid"
	gormsqlite "gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
	"modernc.org/sqlite"

	"github.com/stealthy-developer/UptimeHub/master/internal/database/dialect"
)

// sqliteDriver is modernc.org/sqlite, a SQLite in plain Go, with times stored
// the way described at sqliteTime
const sqliteDriver = "uptimehub-sqlite"

func init() {
	sql.Register(sqliteDriver, timeDriver{&sqlite.Driver{}})
}

// OpenSQLite opens the database file at path and creates it if needed
func OpenSQLite(path string, cfg *gorm.Config) (*gorm.DB, error) {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("create the folder of the database file: %w", err)
		}
	}
	params := url.Values{"_txlock": {"immediate"}, "_pragma": {
		"busy_timeout(10000)",      // wait for another write instead of failing
		"auto_vacuum(incremental)", // only works before the first table exists
		"journal_mode(WAL)",        // reading goes on during a write
		"synchronous(NORMAL)",
		"foreign_keys(1)",
	}}
	pool, err := sql.Open(sqliteDriver, "file:"+(&url.URL{Path: path}).EscapedPath()+"?"+params.Encode())
	if err != nil {
		return nil, err
	}
	// One connection writes at a time; a few let pages load meanwhile
	pool.SetMaxOpenConns(4)
	pool.SetMaxIdleConns(2)

	cfg.CreateBatchSize = 1000 // SQLite allows about 32,000 values in a statement
	db, err := gorm.Open(&gormsqlite.Dialector{Conn: pool}, cfg)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return db, db.Callback().Create().Before("gorm:create").Register("uptimehub:defaults", fillDefaults)
}

// FreeSpace gives the space of deleted rows in a SQLite file back to the
// disk. PostgreSQL looks after its own.
func FreeSpace(db *gorm.DB) error {
	if !dialect.IsSQLite(db) {
		return nil
	}
	// It gives back one page for every row that is read
	rows, err := db.Raw("PRAGMA incremental_vacuum").Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
	}
	return rows.Err()
}

// Backup writes a copy of a SQLite database to a new file at path. It is safe
// while UptimeHub is running.
func Backup(db *gorm.DB, path string) error {
	if !dialect.IsSQLite(db) {
		return errors.New("only for SQLite; use pg_dump for PostgreSQL")
	}
	return db.Exec("VACUUM INTO ?", path).Error
}

// fillDefaults sets the values that PostgreSQL would fill in itself: random
// IDs and the current time
func fillDefaults(db *gorm.DB) {
	if db.Statement.Schema == nil {
		return
	}
	for _, field := range db.Statement.Schema.Fields {
		var value func() interface{}
		switch field.DefaultValue {
		case "gen_random_uuid()":
			value = func() interface{} { return uuid.New() }
		case "now()":
			value = func() interface{} { return time.Now() }
		default:
			continue
		}
		fillField(db, field, value)
	}
}

func fillField(db *gorm.DB, field *schema.Field, value func() interface{}) {
	set := func(row reflect.Value) {
		row = reflect.Indirect(row)
		if _, isZero := field.ValueOf(db.Statement.Context, row); isZero {
			_ = db.AddError(field.Set(db.Statement.Context, row, value()))
		}
	}
	switch rows := db.Statement.ReflectValue; rows.Kind() {
	case reflect.Slice, reflect.Array:
		for i := 0; i < rows.Len(); i++ {
			set(rows.Index(i))
		}
	case reflect.Struct:
		set(rows)
	}
}

// sqliteTime is how times are stored: as text, always in UTC and always the
// same length. SQLite has no type for them, and this way comparing the text
// compares the times.
const sqliteTime = "2006-01-02 15:04:05.000000+00:00"

// timeDriver turns times into text on the way in and back on the way out.
// Everything else is left to the driver it wraps.
type timeDriver struct{ driver.Driver }

func (d timeDriver) Open(name string) (driver.Conn, error) {
	c, err := d.Driver.Open(name)
	if err != nil {
		return nil, err
	}
	inner, ok := c.(fullConn)
	if !ok {
		c.Close()
		return nil, fmt.Errorf("unexpected SQLite connection %T", c)
	}
	return timeConn{inner}, nil
}

type fullConn interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.QueryerContext
}

type timeConn struct{ fullConn }

// CheckNamedValue converts one argument of a query
func (timeConn) CheckNamedValue(arg *driver.NamedValue) error {
	v, err := driver.DefaultParameterConverter.ConvertValue(arg.Value)
	if err != nil {
		return err
	}
	if t, ok := v.(time.Time); ok {
		v = t.UTC().Format(sqliteTime)
	}
	arg.Value = v
	return nil
}

func (c timeConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	rows, err := c.fullConn.QueryContext(ctx, query, args)
	if err != nil {
		return nil, err
	}
	return timeRows{rows}, nil
}

func (c timeConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	stmt, err := c.fullConn.PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	inner, ok := stmt.(fullStmt)
	if !ok {
		stmt.Close()
		return nil, fmt.Errorf("unexpected SQLite statement %T", stmt)
	}
	return timeStmt{inner}, nil
}

func (c timeConn) Prepare(query string) (driver.Stmt, error) {
	return c.PrepareContext(context.Background(), query)
}

type fullStmt interface {
	driver.Stmt
	driver.StmtExecContext
	driver.StmtQueryContext
}

type timeStmt struct{ fullStmt }

func (timeStmt) CheckNamedValue(arg *driver.NamedValue) error {
	return timeConn{}.CheckNamedValue(arg)
}

func (s timeStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	rows, err := s.fullStmt.QueryContext(ctx, args)
	if err != nil {
		return nil, err
	}
	return timeRows{rows}, nil
}

type timeRows struct{ driver.Rows }

func (r timeRows) Next(dest []driver.Value) error {
	if err := r.Rows.Next(dest); err != nil {
		return err
	}
	for i, v := range dest {
		if s, ok := v.(string); ok && len(s) == len(sqliteTime) && s[4] == '-' {
			if t, err := time.Parse(sqliteTime, s); err == nil {
				dest[i] = t.UTC()
			}
		}
	}
	return nil
}

// StoredSecret returns the secret kept in the database file under name. It is
// random and made the first time.
func StoredSecret(db *gorm.DB, name string) (string, error) {
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	if err := db.Exec("INSERT INTO settings (name, value) VALUES (?, ?) ON CONFLICT DO NOTHING", name, hex.EncodeToString(random)).Error; err != nil {
		return "", err
	}
	var secret string
	err := db.Raw("SELECT value FROM settings WHERE name = ?", name).Row().Scan(&secret)
	return secret, err
}
