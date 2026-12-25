package database

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/database/dialect"
	"github.com/stealthy-developer/UptimeHub/master/internal/database/migrations"
)

// copiedTables are all tables with data, each one after those that its
// foreign keys point to
var copiedTables = []string{
	"agent_groups", "agents", "services", "check_results", "check_summaries", "uptime_aggregations",
	"incidents", "incident_updates", "changes", "maintenance_windows", "service_places",
	"notification_channels", "alert_logs", "admin_users", "api_keys",
	"sites", "subscribers", "visitor_mails", "domains", "settings",
}

// copiedFrom is the setting that a copied PostgreSQL database gets, with the
// time of the copy
const copiedFrom = "copied_from_file_at"

// ErrNotEmpty is the answer to copying into a database that has data
var ErrNotEmpty = errors.New("the PostgreSQL database already has data in it, and nothing was changed there")

// Rows go to PostgreSQL in batches of about this size
const (
	batchRows  = 2000
	batchBytes = 4 << 20
)

// WasCopied reports whether CopyToPostgres has filled this database
func WasCopied(to *gorm.DB) (bool, error) {
	if there, err := tableExists(to, "settings"); err != nil || !there {
		return false, err
	}
	var n int64
	err := to.Raw("SELECT count(*) FROM settings WHERE name = ?", copiedFrom).Scan(&n).Error
	return n > 0, err
}

// CopyToPostgres copies everything in a SQLite file, see OpenSQLiteAlone, to a
// PostgreSQL database that is empty. All of it arrives or nothing does. The
// file only gets the newest schema, as with an upgrade, and keeps its data.
// done is called with every table and its number of rows.
func CopyToPostgres(from, to *gorm.DB, done func(table string, rows int64)) error {
	if !dialect.IsSQLite(from) || dialect.IsSQLite(to) {
		return errors.New("only from SQLite to PostgreSQL")
	}
	if err := knownSchema(from); err != nil {
		return err
	}
	// Before the schema is touched: this may be a database that somebody uses
	if err := mustBeEmpty(to); err != nil {
		return err
	}
	if err := Migrate(from); err != nil {
		return fmt.Errorf("bring the file up to date: %w", err)
	}
	if err := Migrate(to); err != nil {
		return fmt.Errorf("make the tables in PostgreSQL: %w", err)
	}
	if err := sameTables(from); err != nil {
		return err
	}
	return to.Transaction(func(tx *gorm.DB) error {
		// Keeps an UptimeHub that starts right now from writing into it
		if err := tx.Exec("SET LOCAL lock_timeout = '10s'").Error; err != nil {
			return err
		}
		if err := tx.Exec("LOCK TABLE " + strings.Join(copiedTables, ", ") + " IN ACCESS EXCLUSIVE MODE").Error; err != nil {
			return fmt.Errorf("something else is using the PostgreSQL database: %w", err)
		}
		if err := mustBeEmpty(tx); err != nil {
			return err
		}
		for _, table := range copiedTables {
			rows, err := copyTable(from, tx, table)
			if err != nil {
				return fmt.Errorf("copy %s: %w", table, err)
			}
			done(table, rows)
		}
		// PostgreSQL would otherwise know nothing about the rows for a while, and
		// read them the slow way
		if err := tx.Exec("ANALYZE " + strings.Join(copiedTables, ", ")).Error; err != nil {
			return err
		}
		return tx.Exec("INSERT INTO settings (name, value) VALUES (?, ?)", copiedFrom, time.Now().UTC().Format(time.RFC3339)).Error
	})
}

// knownSchema refuses a file that a newer version of UptimeHub has used
func knownSchema(from *gorm.DB) error {
	all, err := migrations.SQLite()
	if err != nil {
		return err
	}
	var newest int
	if err := from.Raw("SELECT MAX(version) FROM schema_migrations").Row().Scan(&newest); err != nil {
		return fmt.Errorf("this is not a database file of UptimeHub: %w", err)
	}
	if newest > all[len(all)-1].Version {
		return errors.New("a newer version of UptimeHub has used this file: copy it with that version")
	}
	return nil
}

func tableExists(db *gorm.DB, table string) (there bool, err error) {
	err = db.Raw("SELECT to_regclass(?) IS NOT NULL", table).Row().Scan(&there)
	return there, err
}

func mustBeEmpty(to *gorm.DB) error {
	for _, table := range copiedTables {
		there, err := tableExists(to, table)
		if err != nil {
			return err
		}
		if !there {
			continue
		}
		var filled bool
		if err := to.Raw("SELECT EXISTS (SELECT 1 FROM " + table + ")").Row().Scan(&filled); err != nil {
			return err
		}
		if filled {
			return fmt.Errorf("%w (table %s)", ErrNotEmpty, table)
		}
	}
	return nil
}

// sameTables makes sure that no table is forgotten
func sameTables(from *gorm.DB) error {
	var tables []string
	if err := from.Raw("SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'schema_migrations' ORDER BY name").Scan(&tables).Error; err != nil {
		return err
	}
	known := slices.Sorted(slices.Values(copiedTables))
	if !slices.Equal(tables, known) {
		return fmt.Errorf("the file has the tables %v, and not %v", tables, known)
	}
	return nil
}

type copiedColumn struct {
	Name  string
	Kind  string // its type in PostgreSQL
	Limit *int   // the characters it may have
}

func copyTable(from, to *gorm.DB, table string) (int64, error) {
	columns, err := columnsOf(from, to, table)
	if err != nil {
		return 0, err
	}
	if err := makeRoom(from, to, table, columns); err != nil {
		return 0, err
	}

	// Every row travels as JSON, and PostgreSQL turns the texts into its own
	// types. A row that doesn't fit is an error and not a guess.
	var names, pairs []string
	for _, c := range columns {
		value := `"` + c.Name + `"`
		names = append(names, value)
		switch c.Kind {
		case "jsonb":
			value = "json(" + value + ")"
		case "bytea":
			value = "CASE WHEN " + value + ` IS NOT NULL THEN '\x' || hex(` + value + ") END"
		}
		pairs = append(pairs, "'"+c.Name+"', "+value)
	}
	list := strings.Join(names, ", ")
	insert := "INSERT INTO " + table + " (" + list + ") SELECT " + list + " FROM json_populate_recordset(NULL::" + table + ", CAST(? AS json))"

	rows, err := from.Raw("SELECT json_object(" + strings.Join(pairs, ", ") + ") FROM " + table).Rows()
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	var (
		batch strings.Builder
		size  int64
		total int64
	)
	send := func() error {
		if size == 0 {
			return nil
		}
		res := to.Exec(insert, "["+batch.String()+"]")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != size {
			return fmt.Errorf("%d of %d rows arrived", res.RowsAffected, size)
		}
		total += size
		size = 0
		batch.Reset()
		return nil
	}
	for rows.Next() {
		var row string
		if err := rows.Scan(&row); err != nil {
			return 0, err
		}
		if size > 0 {
			batch.WriteByte(',')
		}
		batch.WriteString(storable(row))
		if size++; size >= batchRows || batch.Len() >= batchBytes {
			if err := send(); err != nil {
				return 0, err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if err := send(); err != nil {
		return 0, err
	}

	var arrived int64
	if err := to.Raw("SELECT count(*) FROM " + table).Scan(&arrived).Error; err != nil {
		return 0, err
	}
	if arrived != total {
		return 0, fmt.Errorf("%d of %d rows arrived", arrived, total)
	}
	return total, nil
}

// columnsOf returns the columns of a table, which must be the same in both
func columnsOf(from, to *gorm.DB, table string) ([]copiedColumn, error) {
	var here []string
	if err := from.Raw("SELECT name FROM pragma_table_info(?) ORDER BY name", table).Scan(&here).Error; err != nil {
		return nil, err
	}
	var there []copiedColumn
	if err := to.Raw(`SELECT column_name AS name, data_type AS kind, character_maximum_length AS "limit"
		FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ?`, table).Scan(&there).Error; err != nil {
		return nil, err
	}
	slices.SortFunc(there, func(a, b copiedColumn) int { return strings.Compare(a.Name, b.Name) })
	if !slices.EqualFunc(here, there, func(a string, b copiedColumn) bool { return a == b.Name }) {
		return nil, fmt.Errorf("the columns differ: %v in the file, %v in PostgreSQL", here, there)
	}
	return there, nil
}

// makeRoom lifts PostgreSQL's limit on the length of a text where the file has
// a longer one. SQLite has no such limits, and cutting it off would lose data.
func makeRoom(from, to *gorm.DB, table string, columns []copiedColumn) error {
	for _, c := range columns {
		if c.Limit == nil {
			continue
		}
		var longest int
		if err := from.Raw(`SELECT COALESCE(MAX(length("` + c.Name + `")), 0) FROM ` + table).Row().Scan(&longest); err != nil {
			return err
		}
		if longest > *c.Limit {
			if err := to.Exec("ALTER TABLE " + table + ` ALTER COLUMN "` + c.Name + `" TYPE text`).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// storable takes out of a row in JSON what PostgreSQL can't store in a text:
// zero bytes and broken UTF-8, which the output of a job can have
func storable(row string) string {
	row = strings.ToValidUTF8(row, "\uFFFD")
	const zero = `\u0000`
	if !strings.Contains(row, zero) {
		return row
	}
	var out strings.Builder
	for i := 0; i < len(row); {
		switch {
		case strings.HasPrefix(row[i:], zero):
			i += len(zero)
		case row[i] == '\\' && i+1 < len(row):
			out.WriteString(row[i : i+2]) // \\u0000 is a backslash and a word
			i += 2
		default:
			out.WriteByte(row[i])
			i++
		}
	}
	return out.String()
}
