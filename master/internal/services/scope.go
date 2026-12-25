package services

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// ErrScope is the reason why an alert channel can't be limited the way
// somebody asked for
type ErrScope struct{ error }

// CheckGroups returns the groups that an alert channel is limited to, each one
// once. A group doesn't need a service yet: agents may find one later.
func CheckGroups(groups []string) (models.StringList, error) {
	out := models.StringList{}
	for _, name := range groups {
		name = strings.TrimSpace(name)
		if name == "" || utf8.RuneCountInString(name) > 255 {
			// Leaving it out could leave none, and that means everything
			return nil, ErrScope{errors.New("the name of a group has 1 to 255 characters")}
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out, nil
}

// CheckOnlyServices returns the services that an alert channel is limited to,
// each one once. They must be there, except for those that it had before.
func CheckOnlyServices(db *gorm.DB, ids, before []uuid.UUID) (models.UUIDArray, error) {
	out := models.UUIDArray{}
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return out, nil
	}
	var there []uuid.UUID
	if err := db.Model(&models.Service{}).Where("id IN ?", []uuid.UUID(out)).Pluck("id", &there).Error; err != nil {
		return nil, err
	}
	for _, id := range out {
		if !slices.Contains(there, id) && !slices.Contains(before, id) {
			return nil, ErrScope{fmt.Errorf("there is no service %s", id)}
		}
	}
	return out, nil
}
