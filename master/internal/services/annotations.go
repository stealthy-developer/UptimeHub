package services

import (
	"encoding/json"
	"log"

	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// Annotations are the settings that a discovered service brings along from
// its cluster. What isn't set there is nil.
type Annotations struct {
	Name     *string `json:"name,omitempty"`
	Group    *string `json:"group,omitempty"`
	Interval *int    `json:"interval,omitempty"` // seconds
	Public   *bool   `json:"public,omitempty"`
}

// ApplyAnnotations sets on svc what its annotations ask for and returns the
// columns to save, none when there is nothing new. Only what is different
// from the last time counts. So the admin UI can still change a service, and
// that lasts until somebody changes the annotation itself.
func ApplyAnnotations(svc *models.Service, now Annotations) map[string]interface{} {
	var last Annotations
	if svc.Annotated != "" {
		if err := json.Unmarshal([]byte(svc.Annotated), &last); err != nil {
			last = Annotations{}
		}
	}
	text, err := json.Marshal(now)
	if err != nil || string(text) == svc.Annotated || (svc.Annotated == "" && now == Annotations{}) {
		return nil
	}

	updates := map[string]interface{}{"annotated": string(text)}
	svc.Annotated = string(text)
	if isNew(last.Name, now.Name) {
		svc.Name, updates["name"] = *now.Name, *now.Name
	}
	if isNew(last.Group, now.Group) {
		svc.GroupName, updates["group_name"] = *now.Group, *now.Group
	}
	if isNew(last.Interval, now.Interval) {
		svc.CheckInterval, updates["check_interval"] = *now.Interval, *now.Interval
	}
	if isNew(last.Public, now.Public) {
		svc.IsPublic, updates["is_public"] = *now.Public, *now.Public
	} else if last.Public != nil && *last.Public && now.Public == nil {
		// It was put on the status page by its annotation, which is gone, or
		// isn't allowed to any more
		svc.IsPublic, updates["is_public"] = false, false
	}
	return updates
}

// isNew reports whether an annotation is there and wasn't, or was different
func isNew[T comparable](last, now *T) bool {
	return now != nil && (last == nil || *last != *now)
}

// UpdateAnnotated saves what the annotations of a known service changed. It
// reports whether there was anything.
func UpdateAnnotated(db *gorm.DB, svc *models.Service, now Annotations) (bool, error) {
	updates := ApplyAnnotations(svc, now)
	if updates == nil {
		return false, nil
	}
	if err := db.Model(&models.Service{}).Where("id = ?", svc.ID).Updates(updates).Error; err != nil {
		return false, err
	}
	log.Printf("🏷️  The annotations of %q changed", svc.DiscoveryKey)
	return true, nil
}
