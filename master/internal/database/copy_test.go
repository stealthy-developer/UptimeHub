package database

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// copiedModels has a model for every table but settings
var copiedModels = []interface{}{
	&models.AgentGroup{}, &models.Agent{}, &models.Service{}, &models.CheckResult{}, &models.CheckSummary{},
	&models.UptimeAggregation{}, &models.Incident{}, &models.IncidentUpdate{}, &models.Change{},
	&models.MaintenanceWindow{}, &models.NotificationChannel{}, &models.AlertLog{}, &models.AdminUser{},
	&models.APIKey{}, &models.Site{}, &models.Subscriber{}, &models.VisitorMail{}, &models.Domain{},
	&models.ServicePlace{},
}

const awkward = `it's "é" \ \u0000 %s $1 ? 🚀` + "\t\n"

// filled returns a row that has a value in every column
func filled(t *testing.T, db *gorm.DB, model interface{}, ids map[string]uuid.UUID) interface{} {
	t.Helper()
	stmt := &gorm.Statement{DB: db}
	if err := stmt.Parse(model); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 24, 15, 4, 5, 123456000, time.UTC)
	row := reflect.New(reflect.TypeOf(model).Elem())
	for _, f := range stmt.Schema.Fields {
		if f.DBName == "" {
			continue
		}
		var value interface{}
		kind := f.FieldType
		for kind.Kind() == reflect.Pointer {
			kind = kind.Elem()
		}
		switch kind {
		case reflect.TypeOf(uuid.UUID{}):
			value = uuid.New()
			if id, ok := ids[f.DBName]; ok {
				value = id
			}
		case reflect.TypeOf(time.Time{}):
			value = at
		case reflect.TypeOf(gorm.DeletedAt{}):
			value = gorm.DeletedAt{Time: at, Valid: true}
		case reflect.TypeOf(models.JSON{}):
			value = models.JSON{"key": awkward, "list": []interface{}{"a", 1.5}, "none": nil}
		case reflect.TypeOf(models.StringMap{}):
			value = models.StringMap{"X-Key": awkward}
		case reflect.TypeOf(models.StringList{}):
			value = models.StringList{awkward, "Shop, food"}
		case reflect.TypeOf(models.UUIDArray{}):
			value = models.UUIDArray{uuid.New(), uuid.New()}
		case reflect.TypeOf([]byte{}):
			value = []byte{0, 0xff, '\\', 'x', '\''}
		default:
			switch kind.Kind() {
			case reflect.String:
				value = awkward
				if f.Size > 0 && f.Size < len(awkward) {
					value = "é"
				}
			case reflect.Bool:
				value = true
			case reflect.Int, reflect.Int64:
				value = 1
			case reflect.Float64:
				value = 99.97
			default:
				t.Fatalf("%s.%s: no value for a %s", stmt.Schema.Name, f.Name, kind)
			}
		}
		if err := f.Set(context.Background(), row.Elem(), value); err != nil {
			t.Fatalf("%s.%s: %v", stmt.Schema.Name, f.Name, err)
		}
	}
	if err := db.Create(row.Interface()).Error; err != nil {
		t.Fatalf("%s: %v", stmt.Schema.Name, err)
	}
	return row.Interface()
}

// stored returns all rows of a model's table as texts, deleted ones too
func stored(t *testing.T, db *gorm.DB, model interface{}) []string {
	t.Helper()
	stmt := &gorm.Statement{DB: db}
	if err := stmt.Parse(model); err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, f := range stmt.Schema.PrimaryFields {
		order = append(order, f.DBName)
	}
	rows := reflect.New(reflect.SliceOf(reflect.TypeOf(model).Elem()))
	if err := db.Unscoped().Order(strings.Join(order, ", ")).Find(rows.Interface()).Error; err != nil {
		t.Fatal(err)
	}
	var out []string
	for i := 0; i < rows.Elem().Len(); i++ {
		var text strings.Builder
		for _, f := range stmt.Schema.Fields {
			if f.DBName != "" {
				fmt.Fprintf(&text, "%s=%s ", f.DBName, asText(f, rows.Elem().Index(i)))
			}
		}
		out = append(out, text.String())
	}
	return out
}

func asText(f *schema.Field, row reflect.Value) string {
	value := reflect.ValueOf(f.ReflectValueOf(context.Background(), row).Interface())
	for value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return "nothing"
		}
		value = value.Elem()
	}
	if at, ok := value.Interface().(time.Time); ok {
		return at.UTC().Format(time.RFC3339Nano)
	}
	if deleted, ok := value.Interface().(gorm.DeletedAt); ok {
		return fmt.Sprint(deleted.Valid, deleted.Time.UTC())
	}
	return fmt.Sprintf("%#v", value.Interface())
}

func fullFile(t *testing.T) (db *gorm.DB, service uuid.UUID) {
	t.Helper()
	db = migratedFile(t)
	ids := map[string]uuid.UUID{}
	for _, model := range copiedModels {
		switch row := filled(t, db, model, ids).(type) {
		case *models.AgentGroup:
			ids["agent_group_id"] = row.ID
		case *models.Agent:
			ids["agent_id"] = row.ID
		case *models.Service:
			ids["service_id"] = row.ID
		case *models.Incident:
			ids["incident_id"] = row.ID
		case *models.NotificationChannel:
			ids["channel_id"] = row.ID
		case *models.AdminUser:
			ids["user_id"] = row.ID
		}
	}
	return db, ids["service_id"]
}

func count(t *testing.T, db *gorm.DB, table string) (n int64) {
	t.Helper()
	if err := db.Raw("SELECT count(*) FROM " + table).Scan(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func TestCopyToPostgres(t *testing.T) {
	to := freshDB(t, "uptimehub_copy")
	from, service := fullFile(t)

	// What SQLite takes and PostgreSQL doesn't, empty columns, and enough rows
	// for several batches
	long := strings.Repeat("ü", 300)
	if err := from.Create(&models.Service{Name: long, Type: "http"}).Error; err != nil {
		t.Fatal(err)
	}
	checks := make([]models.CheckResult, 2*batchRows+500)
	start := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	for i := range checks {
		checks[i] = models.CheckResult{ServiceID: service, AgentID: uuid.New(), IsUp: i%7 > 0, ResponseTime: i, CheckedAt: start.Add(time.Duration(i) * time.Second)}
	}
	if err := from.Create(&checks).Error; err != nil {
		t.Fatal(err)
	}
	secret, err := StoredSecret(from, "jwt_secret")
	if err != nil {
		t.Fatal(err)
	}

	rows := map[string]int64{}
	if err := CopyToPostgres(from, to, func(table string, n int64) { rows[table] = n }); err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(copiedTables) || rows["check_results"] != int64(len(checks)+1) || rows["services"] != 2 {
		t.Errorf("copied %v", rows)
	}
	for _, model := range copiedModels {
		want, got := stored(t, from, model), stored(t, to, model)
		if len(want) == 0 || !reflect.DeepEqual(want, got) {
			for i := range want {
				if i >= len(got) || want[i] != got[i] {
					t.Errorf("%T, row %d of %d and %d:\n in the file     %s\n in PostgreSQL   %s", model, i, len(want), len(got), want[i], append(got, make([]string, i+1)...)[i])
					break
				}
			}
		}
	}
	if got, err := StoredSecret(to, "jwt_secret"); err != nil || got != secret {
		t.Errorf("sessions end: %v", err)
	}
	if copied, err := WasCopied(to); err != nil || !copied {
		t.Errorf("WasCopied = %v, %v", copied, err)
	}

	// Never over data that is there
	if err := CopyToPostgres(from, to, func(string, int64) {}); !errors.Is(err, ErrNotEmpty) {
		t.Errorf("a second copy: %v", err)
	}
	if n := count(t, to, "services"); n != 2 {
		t.Errorf("%d services after a second try", n)
	}
	// UptimeHub works with it, and so does the next upgrade
	if err := Migrate(to); err != nil {
		t.Fatal(err)
	}
	if err := to.Create(&models.Service{Name: "new", Type: "http"}).Error; err != nil {
		t.Error(err)
	}
}

func TestCopyIsAllOrNothing(t *testing.T) {
	to := freshDB(t, "uptimehub_copy_broken")
	from, _ := fullFile(t)
	nothing := func(when string) {
		t.Helper()
		for _, table := range copiedTables {
			if n := count(t, to, table); n > 0 {
				t.Errorf("%s: %d rows in %s", when, n, table)
			}
		}
		if copied, err := WasCopied(to); err != nil || copied {
			t.Errorf("%s: WasCopied = %v, %v", when, copied, err)
		}
	}
	if copied, err := WasCopied(to); err != nil || copied {
		t.Errorf("an empty database: WasCopied = %v, %v", copied, err)
	}
	if err := from.Exec("UPDATE visitor_mails SET created_at = 'last week'").Error; err != nil { // near the end
		t.Fatal(err)
	}
	if err := CopyToPostgres(from, to, func(string, int64) {}); err == nil || !strings.Contains(err.Error(), "visitor_mails") {
		t.Fatalf("a row that PostgreSQL can't read: %v", err)
	}
	nothing("after a mistake")
	if err := from.Exec("UPDATE visitor_mails SET created_at = '2026-12-24 15:04:05.000000+00:00'").Error; err != nil {
		t.Fatal(err)
	}

	// A table that the tool doesn't know would be lost
	if err := from.Exec("CREATE TABLE notes (id text)").Error; err != nil {
		t.Fatal(err)
	}
	if err := CopyToPostgres(from, to, func(string, int64) {}); err == nil || !strings.Contains(err.Error(), "notes") {
		t.Errorf("a table that nobody knows: %v", err)
	}
	from.Exec("DROP TABLE notes")
	from.Exec("INSERT INTO schema_migrations (version, name) VALUES (9999, 'from_the_future')")
	if err := CopyToPostgres(from, to, func(string, int64) {}); err == nil || !strings.Contains(err.Error(), "newer version") {
		t.Errorf("a file of a newer version: %v", err)
	}
	from.Exec("DELETE FROM schema_migrations WHERE version = 9999")
	nothing("after refusals")

	if err := CopyToPostgres(from, to, func(string, int64) {}); err != nil {
		t.Errorf("with everything right again: %v", err)
	}
}

// Two on one file would lose what the server writes after the copy
func TestOpenSQLiteAlone(t *testing.T) {
	quiet := func() *gorm.Config { return &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)} }
	path := filepath.Join(t.TempDir(), "uptimehub.db")
	server := openFile(t, path)
	if err := Migrate(server); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenSQLiteAlone(path, quiet()); err == nil || !strings.Contains(err.Error(), "stop UptimeHub first") {
		t.Fatalf("while the server runs: %v", err)
	}
	pool, err := server.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.Close()

	alone, err := OpenSQLiteAlone(path, quiet())
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(alone); err != nil {
		t.Error(err)
	}
	if count(t, alone, "schema_migrations") == 0 {
		t.Error("the file is empty")
	}
	if pool, err := alone.DB(); err == nil {
		pool.Close()
	}
	if again := openFile(t, path); count(t, again, "schema_migrations") == 0 {
		t.Error("the server can't use the file afterwards")
	}
}

func TestStorable(t *testing.T) {
	for in, want := range map[string]string{
		`{"a":"plain é"}`:            `{"a":"plain é"}`,
		`{"a":"x\u0000y\u0000"}`:     `{"a":"xy"}`,
		`{"a":"\\u0000 \\\u0000\\"}`: `{"a":"\\u0000 \\\\"}`,
		"{\"a\":\"\xff\"}":           "{\"a\":\"\uFFFD\"}",
	} {
		if got := storable(in); got != want {
			t.Errorf("storable(%q) = %q, want %q", in, got, want)
		}
	}
}
