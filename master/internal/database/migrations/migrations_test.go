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

func TestEmbeddedMigrationsLoad(t *testing.T) {
	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range all {
		if m.Version != i+1 {
			t.Fatalf("migration versions must be 1..n without gaps, got %d at position %d", m.Version, i)
		}
	}
}
