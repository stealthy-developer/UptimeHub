package services

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"strings"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/config"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// SeedDefaultAdmin creates the initial admin user if none exist.
// Email and password come from ADMIN_EMAIL / ADMIN_PASSWORD. When no password
// is configured, development uses "admin123" for a friction-free first run;
// production generates a random one and prints it once to the logs.
func SeedDefaultAdmin(db *gorm.DB, cfg *config.Config) {
	var count int64
	db.Model(&models.AdminUser{}).Count(&count)
	if count > 0 {
		return
	}

	password := cfg.AdminPassword
	generated := false
	if password == "" {
		if cfg.IsDevelopment() {
			password = "admin123"
		} else {
			var err error
			if password, err = randomPassword(); err != nil {
				log.Printf("Error generating admin password: %v", err)
				return
			}
			generated = true
		}
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		log.Printf("Error hashing default admin password: %v", err)
		return
	}

	admin := models.AdminUser{
		Email:        cfg.AdminEmail,
		PasswordHash: string(hash),
		Name:         "Admin",
		Role:         "admin",
	}

	if err := db.Create(&admin).Error; err != nil {
		log.Printf("Error creating default admin: %v", err)
		return
	}

	if generated {
		log.Printf("🔑 Admin user created: %s", cfg.AdminEmail)
		log.Printf("🔑 Generated admin password (shown once, store it now): %s", password)
	} else {
		log.Printf("🔑 Admin user created: %s", cfg.AdminEmail)
	}
}

func randomPassword() (string, error) {
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}

// ResetPassword gives a user a new random password and returns it. The
// user's sessions end, and an account that is locked after too many wrong
// passwords opens again.
func ResetPassword(db *gorm.DB, email string) (string, error) {
	var user models.AdminUser
	if err := db.Where("LOWER(email) = ?", strings.ToLower(strings.TrimSpace(email))).Limit(1).Find(&user).Error; err != nil {
		return "", err
	}
	if user.Email == "" {
		var admins []string
		if err := db.Model(&models.AdminUser{}).Where("role = 'admin'").Order("created_at").Limit(5).Pluck("email", &admins).Error; err != nil {
			return "", err
		}
		return "", fmt.Errorf("there is no user %q; admins are: %s", email, strings.Join(admins, ", "))
	}
	password, err := randomPassword()
	if err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return password, db.Model(&user).Updates(map[string]interface{}{
		"password_hash": string(hash),
		"token_version": user.TokenVersion + 1,
	}).Error
}
