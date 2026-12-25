package models

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/google/uuid"
)

// JSON is a custom type for JSONB columns (text in SQLite)
type JSON map[string]interface{}

func (j JSON) Value() (driver.Value, error) {
	if j == nil {
		return "{}", nil
	}
	b, err := json.Marshal(j)
	return string(b), err
}

func (j *JSON) Scan(value interface{}) error {
	if value == nil {
		*j = JSON{}
		return nil
	}
	bytes, err := scanBytes(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(bytes, j)
}

// StringMap is a JSONB column (text in SQLite) that holds texts by name
type StringMap map[string]string

// Names returns the names, sorted
func (m StringMap) Names() []string { return slices.Sorted(maps.Keys(m)) }

func (m StringMap) Value() (driver.Value, error) {
	if m == nil {
		return "{}", nil
	}
	b, err := json.Marshal(m)
	return string(b), err
}

func (m *StringMap) Scan(value interface{}) error {
	*m = StringMap{}
	if value == nil {
		return nil
	}
	bytes, err := scanBytes(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(bytes, m)
}

// StringList is a JSONB column (text in SQLite) that holds a list of texts
type StringList []string

func (l StringList) Value() (driver.Value, error) {
	if l == nil {
		return "[]", nil
	}
	b, err := json.Marshal([]string(l))
	return string(b), err
}

func (l *StringList) Scan(value interface{}) error {
	*l = StringList{}
	if value == nil {
		return nil
	}
	bytes, err := scanBytes(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(bytes, (*[]string)(l))
}

// MarshalJSON writes an empty list as [] and not as null
func (l StringList) MarshalJSON() ([]byte, error) {
	if l == nil {
		return []byte("[]"), nil
	}
	return json.Marshal([]string(l))
}

// UUIDArray is a custom type for UUID[] columns in PostgreSQL. SQLite stores
// the same notation, {"id","id"}, as text.
type UUIDArray []uuid.UUID

func (a UUIDArray) Value() (driver.Value, error) {
	if len(a) == 0 {
		return "{}", nil
	}
	result := "{"
	for i, id := range a {
		if i > 0 {
			result += ","
		}
		result += fmt.Sprintf("%q", id.String())
	}
	result += "}"
	return result, nil
}

func (a *UUIDArray) Scan(value interface{}) error {
	if value == nil {
		*a = UUIDArray{}
		return nil
	}
	bytes, err := scanBytes(value)
	if err != nil {
		return err
	}

	str := string(bytes)
	if str == "{}" || str == "" {
		*a = UUIDArray{}
		return nil
	}

	// Parse PostgreSQL array format: {"uuid1","uuid2"}
	str = str[1 : len(str)-1] // remove { }
	var result UUIDArray
	for _, part := range splitPGArray(str) {
		id, err := uuid.Parse(part)
		if err != nil {
			return fmt.Errorf("failed to parse UUID %q: %w", part, err)
		}
		result = append(result, id)
	}
	*a = result
	return nil
}

func splitPGArray(s string) []string {
	var parts []string
	var current string
	inQuote := false
	for _, c := range s {
		switch {
		case c == '"':
			inQuote = !inQuote
		case c == ',' && !inQuote:
			parts = append(parts, current)
			current = ""
		default:
			current += string(c)
		}
	}
	if current != "" {
		parts = append(parts, current)
	}
	return parts
}

// scanBytes accepts the forms PostgreSQL drivers return text-like values in:
// []byte, or string (pgx returns string for jsonb and arrays in some paths,
// for example values read back with RETURNING after an insert).
func scanBytes(value interface{}) ([]byte, error) {
	switch v := value.(type) {
	case []byte:
		return v, nil
	case string:
		return []byte(v), nil
	default:
		return nil, fmt.Errorf("unsupported type %T", value)
	}
}
