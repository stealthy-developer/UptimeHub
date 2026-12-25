// Package dialect lets one SQL query run on PostgreSQL and on SQLite.
//
// Queries are written for PostgreSQL with four extra functions, and are free
// of now(), intervals and :: casts (pass times as parameters instead):
//
//	EPOCH(column)         seconds since 1970, with fractions
//	COVERS(column, id)    a maintenance window's service_ids apply to the service
//	HAS(column, id)       a list of IDs, such as a service's also_from, has this one
//	BUCKET(column, @step) EPOCH rounded down to a multiple of @step, whole seconds
package dialect

import (
	"regexp"

	"gorm.io/gorm"
)

// Names of the supported databases, as GORM reports them
const (
	Postgres = "postgres"
	SQLite   = "sqlite"
)

// IsSQLite reports whether db is a SQLite file
func IsSQLite(db *gorm.DB) bool {
	return db.Name() == SQLite
}

type rule struct {
	find    *regexp.Regexp
	replace string
}

var (
	epoch    = regexp.MustCompile(`\bEPOCH\(([\w.]+)\)`)
	bucket   = regexp.MustCompile(`\bBUCKET\(([\w.]+), (@\w+)\)`)
	covers   = regexp.MustCompile(`\bCOVERS\(([\w.]+), ([\w.?]+)\)`)
	has      = regexp.MustCompile(`\bHAS\(([\w.]+), ([\w.?]+)\)`)
	least    = regexp.MustCompile(`\bLEAST\(`)
	greatest = regexp.MustCompile(`\bGREATEST\(`)
)

var rules = map[string][]rule{
	Postgres: {
		{bucket, `CAST(floor(EXTRACT(EPOCH FROM $1) / $2) * $2 AS bigint)`},
		{epoch, `CAST(EXTRACT(EPOCH FROM $1) AS double precision)`},
		{covers, `($1 IS NULL OR cardinality($1) = 0 OR $2 = ANY($1))`},
		{has, `($2 = ANY($1))`},
	},
	SQLite: {
		{bucket, `unixepoch($1) / $2 * $2`},
		{epoch, `unixepoch($1, 'subsec')`},
		// Stored as text: {"id","id"}
		{covers, `($1 IS NULL OR $1 = '{}' OR instr($1, $2) > 0)`},
		{has, `(instr($1, $2) > 0)`},
		// Careful: one NULL makes the result NULL, unlike in PostgreSQL
		{least, `MIN(`},
		{greatest, `MAX(`},
	},
}

// SQL returns query in the dialect of db
func SQL(db *gorm.DB, query string) string {
	return translate(db.Name(), query)
}

func translate(name, query string) string {
	for _, r := range rules[name] {
		query = r.find.ReplaceAllString(query, r.replace)
	}
	return query
}
