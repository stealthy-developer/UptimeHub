package migrations

import (
	"reflect"
	"testing"
	"testing/fstest"
)

func TestSplit(t *testing.T) {
	script := `
-- leading comment; with a semicolon
CREATE TABLE a (x text DEFAULT 'it''s; fine');
/* block; comment */
DO $$
BEGIN
  IF true THEN PERFORM 1; END IF;
END $$;
DO $body$ BEGIN PERFORM ';'; END $body$;
SELECT 1
`
	got := Split(script)
	want := []string{
		"-- leading comment; with a semicolon\nCREATE TABLE a (x text DEFAULT 'it''s; fine')",
		"/* block; comment */\nDO $$\nBEGIN\n  IF true THEN PERFORM 1; END IF;\nEND $$",
		"DO $body$ BEGIN PERFORM ';'; END $body$",
		"SELECT 1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Split:\n got %q\nwant %q", got, want)
	}
}

func TestSplitDropsCommentOnly(t *testing.T) {
	if got := Split("-- nothing here\n;\n  ;"); len(got) != 0 {
		t.Fatalf("want no statements, got %q", got)
	}
}

func TestLoadOrdersAndValidates(t *testing.T) {
	fsys := fstest.MapFS{
		"0002_second.sql": {Data: []byte("SELECT 2;")},
		"0001_first.sql":  {Data: []byte("SELECT 1; SELECT 11;")},
		"README.txt":      {Data: []byte("ignored")},
	}
	got, err := load(fsys)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Version != 1 || got[1].Version != 2 || got[0].Name != "first" || len(got[0].Statements) != 2 {
		t.Fatalf("unexpected migrations: %+v", got)
	}

	if _, err := load(fstest.MapFS{"1_bad.sql": {Data: []byte("SELECT 1;")}}); err == nil {
		t.Fatal("bad file name accepted")
	}
	if _, err := load(fstest.MapFS{
		"0001_a.sql": {Data: []byte("SELECT 1;")},
		"0001_b.sql": {Data: []byte("SELECT 1;")},
	}); err == nil {
		t.Fatal("duplicate version accepted")
	}
	if _, err := load(fstest.MapFS{"0001_empty.sql": {Data: []byte("-- nothing")}}); err == nil {
		t.Fatal("empty migration accepted")
	}
}

// A schema change needs a file for each database, with the same number
func TestEmbeddedMigrations(t *testing.T) {
	const sqliteStart = 6 // its first file stands for PostgreSQL's first six
	last := map[string]int{}
	for _, db := range []struct {
		name  string
		load  func() ([]Migration, error)
		first int
	}{{"PostgreSQL", Postgres, 1}, {"SQLite", SQLite, sqliteStart}} {
		all, err := db.load()
		if err != nil {
			t.Fatal(err)
		}
		for i, m := range all {
			if m.Version != db.first+i {
				t.Fatalf("%s: got version %d at position %d, want %d without gaps", db.name, m.Version, i, db.first+i)
			}
			last[db.name] = m.Version
		}
	}
	if last["PostgreSQL"] != last["SQLite"] {
		t.Errorf("the newest migrations differ: %v", last)
	}
}
