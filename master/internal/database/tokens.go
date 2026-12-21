package database

import (
	"log"

	"gorm.io/gorm"
)

// hashLegacyTokens replaces agent and enrollment tokens that were stored in
// plain text (before tokens were hashed) with their SHA-256 digest, in the
// same format as security.HashToken. It is idempotent: digests already start
// with "sha256:" and are left alone. Agents keep working, because they still
// present the same plaintext token, which the master now hashes on lookup.
func hashLegacyTokens(db *gorm.DB) error {
	for _, table := range []string{"agents", "agent_groups"} {
		res := db.Exec(`UPDATE ` + table + ` SET token = 'sha256:' || encode(sha256(convert_to(token, 'UTF8')), 'hex') WHERE token NOT LIKE 'sha256:%'`)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected > 0 {
			log.Printf("🔒 Hashed %d plaintext token(s) in %s", res.RowsAffected, table)
		}
	}
	return nil
}
