package models

import (
	"testing"

	"github.com/google/uuid"
)

func TestJSONScan(t *testing.T) {
	for _, in := range []interface{}{[]byte(`{"a":1}`), `{"a":1}`} {
		var j JSON
		if err := j.Scan(in); err != nil {
			t.Fatalf("Scan(%T): %v", in, err)
		}
		if j["a"] != float64(1) {
			t.Fatalf("Scan(%T) = %v", in, j)
		}
	}
	var j JSON
	if err := j.Scan(nil); err != nil || j == nil || len(j) != 0 {
		t.Fatalf("Scan(nil) = %v, %v", j, err)
	}
	if err := j.Scan(42); err == nil {
		t.Fatal("Scan(int) should fail")
	}
}

func TestUUIDArrayScan(t *testing.T) {
	id := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	for _, in := range []interface{}{[]byte(`{"` + id.String() + `"}`), "{" + id.String() + "}", "{}"} {
		var a UUIDArray
		if err := a.Scan(in); err != nil {
			t.Fatalf("Scan(%v): %v", in, err)
		}
		if in != "{}" && (len(a) != 1 || a[0] != id) {
			t.Fatalf("Scan(%v) = %v", in, a)
		}
	}
}
