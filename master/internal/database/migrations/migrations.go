// Package migrations holds the master's versioned SQL schema migrations.
//
// Each file is named NNNN_description.sql and runs once, in order, inside a
// transaction. Applied versions are recorded in the schema_migrations table.
// To change the schema, add a new file with the next number; never edit a
// file that has been released. PostgreSQL's files are in this folder and
// SQLite's in sqlite/: a change needs one in each, with the same number.
package migrations

import (
	"embed"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

//go:embed *.sql sqlite/*.sql
var files embed.FS

// Migration is one versioned SQL file.
type Migration struct {
	Version    int
	Name       string
	Statements []string
}

var fileName = regexp.MustCompile(`^(\d{4})_([a-z0-9_]+)\.sql$`)

// Postgres returns every migration for PostgreSQL, ordered by version.
func Postgres() ([]Migration, error) {
	return load(files)
}

// SQLite returns every migration for SQLite, ordered by version.
func SQLite() ([]Migration, error) {
	sub, err := fs.Sub(files, "sqlite")
	if err != nil {
		return nil, err
	}
	return load(sub)
}

func load(fsys fs.FS) ([]Migration, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, err
	}
	var out []Migration
	seen := map[int]string{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		m := fileName.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("migration %q: name must look like 0001_description.sql", e.Name())
		}
		version, _ := strconv.Atoi(m[1])
		if other, dup := seen[version]; dup {
			return nil, fmt.Errorf("migrations %q and %q share version %d", other, e.Name(), version)
		}
		seen[version] = e.Name()
		body, err := fs.ReadFile(fsys, e.Name())
		if err != nil {
			return nil, err
		}
		stmts := Split(string(body))
		if len(stmts) == 0 {
			return nil, fmt.Errorf("migration %q has no statements", e.Name())
		}
		out = append(out, Migration{Version: version, Name: m[2], Statements: stmts})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

// Split cuts a SQL script into statements at semicolons that are outside
// quotes, dollar-quoted bodies (DO $$ ... $$) and comments. Comment-only
// pieces are dropped.
func Split(script string) []string {
	var (
		out    []string
		cur    strings.Builder
		i      int
		dollar string // active dollar-quote tag, e.g. "$$" or "$body$"
	)
	flush := func() {
		stmt := strings.TrimSpace(cur.String())
		cur.Reset()
		if stmt != "" && !onlyComments(stmt) {
			out = append(out, stmt)
		}
	}
	for i < len(script) {
		c := script[i]
		switch {
		case dollar != "":
			if strings.HasPrefix(script[i:], dollar) {
				cur.WriteString(dollar)
				i += len(dollar)
				dollar = ""
				continue
			}
		case c == '\'':
			// single-quoted string; '' is an escaped quote
			j := i + 1
			for j < len(script) {
				if script[j] == '\'' {
					if j+1 < len(script) && script[j+1] == '\'' {
						j += 2
						continue
					}
					break
				}
				j++
			}
			end := j + 1
			if end > len(script) {
				end = len(script)
			}
			cur.WriteString(script[i:end])
			i = end
			continue
		case c == '-' && strings.HasPrefix(script[i:], "--"):
			j := strings.IndexByte(script[i:], '\n')
			if j < 0 {
				j = len(script) - i
			}
			cur.WriteString(script[i : i+j])
			i += j
			continue
		case c == '/' && strings.HasPrefix(script[i:], "/*"):
			j := strings.Index(script[i+2:], "*/")
			end := len(script)
			if j >= 0 {
				end = i + 2 + j + 2
			}
			cur.WriteString(script[i:end])
			i = end
			continue
		case c == '$':
			if m := dollarTag.FindString(script[i:]); m != "" {
				dollar = m
				cur.WriteString(m)
				i += len(m)
				continue
			}
		case c == ';':
			flush()
			i++
			continue
		}
		cur.WriteByte(c)
		i++
	}
	flush()
	return out
}

var dollarTag = regexp.MustCompile(`^\$[A-Za-z_]*\$`)

func onlyComments(stmt string) bool {
	for _, line := range strings.Split(stmt, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "--") {
			return false
		}
	}
	return true
}
