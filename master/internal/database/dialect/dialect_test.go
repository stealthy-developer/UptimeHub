package dialect

import "testing"

func TestTranslate(t *testing.T) {
	const query = `SELECT EPOCH(r.checked_at), BUCKET(at, @step), LEAST(a, b), GREATEST(a, b) WHERE COVERS(m.service_ids, s.id) AND COVERS(service_ids, ?) AND HAS(also_from, ?)`
	for name, want := range map[string]string{
		Postgres: `SELECT CAST(EXTRACT(EPOCH FROM r.checked_at) AS double precision), CAST(floor(EXTRACT(EPOCH FROM at) / @step) * @step AS bigint), LEAST(a, b), GREATEST(a, b) ` +
			`WHERE (m.service_ids IS NULL OR cardinality(m.service_ids) = 0 OR s.id = ANY(m.service_ids)) AND (service_ids IS NULL OR cardinality(service_ids) = 0 OR ? = ANY(service_ids)) AND (? = ANY(also_from))`,
		SQLite: `SELECT unixepoch(r.checked_at, 'subsec'), unixepoch(at) / @step * @step, MIN(a, b), MAX(a, b) ` +
			`WHERE (m.service_ids IS NULL OR m.service_ids = '{}' OR instr(m.service_ids, s.id) > 0) AND (service_ids IS NULL OR service_ids = '{}' OR instr(service_ids, ?) > 0) AND (instr(also_from, ?) > 0)`,
	} {
		if got := translate(name, query); got != want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, want)
		}
	}
}
