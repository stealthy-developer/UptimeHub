package database

import (
	"crypto/rand"
	"encoding/hex"

	"gorm.io/gorm"
)

// StoredSecret returns the secret kept in the database under name. It is
// random and made the first time.
func StoredSecret(db *gorm.DB, name string) (string, error) {
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	if err := db.Exec("INSERT INTO settings (name, value) VALUES (?, ?) ON CONFLICT DO NOTHING", name, hex.EncodeToString(random)).Error; err != nil {
		return "", err
	}
	var secret string
	err := db.Raw("SELECT value FROM settings WHERE name = ?", name).Row().Scan(&secret)
	return secret, err
}
