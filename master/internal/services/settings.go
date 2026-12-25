package services

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/checks/checker"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// What the admin and the file (package setup) share

// containerName is what Docker allows as a name
var containerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]+$`)

var siteColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// ValidateAddress tells whether a service of this type can be checked at an
// address
func ValidateAddress(serviceType, address string) error {
	switch serviceType {
	case Heartbeat:
		if address != "" {
			return errors.New("a scheduled job has no address: it calls UptimeHub")
		}
		return nil
	case ContainerCheck:
		if !containerName.MatchString(address) {
			return errors.New("enter the container's name, such as postgres")
		}
		return nil
	case checker.DNS:
		return checker.ValidateDNS(address, "A", "")
	case checker.Ping:
		return checker.ValidatePing(address)
	case "tcp":
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return errors.New("TCP address must be in format host:port")
		}
		if port == "" {
			return errors.New("TCP address must specify a port")
		}
		if host == "" {
			return errors.New("TCP address must specify a host")
		}
		return nil
	}

	// Default to HTTP validation
	parsed, err := url.ParseRequestURI(address)
	if err != nil {
		return errors.New("invalid HTTP URL format")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New("URL scheme must be http or https")
	}
	if len(address) > 2048 {
		return errors.New("the address can be 2048 characters long")
	}
	return nil
}

// MaxSlowMs is the highest limit for a slow answer: the longest timeout
const MaxSlowMs = 300_000

// HasResponseTime reports whether a service of this type can be slow
func HasResponseTime(serviceType string) bool {
	return serviceType == "http" || serviceType == "" || serviceType == "tcp" || serviceType == checker.Ping
}

// ValidateChecks tells whether the checks of a service can have its settings:
// what the answer must look like, and from when on it is slow
func ValidateChecks(svc models.Service) error {
	if svc.Type == checker.DNS {
		if err := checker.ValidateDNS(svc.URL, svc.DNSRecord, svc.ExpectText); err != nil {
			return err
		}
	} else if svc.DNSRecord != "" {
		return errors.New("only a DNS check has a type of record")
	}
	web := svc.Type == "http" || svc.Type == ""
	if svc.Type == checker.DNS && (svc.StatusCodes != "" || len(svc.Headers) > 0) {
		return errors.New("status codes and headers are for web addresses")
	}
	if !web && svc.Type != checker.DNS && (svc.ExpectText != "" || svc.StatusCodes != "" || len(svc.Headers) > 0) {
		return errors.New("a text, status codes and headers are for web addresses")
	}
	if !HasResponseTime(svc.Type) && svc.SlowMs != 0 {
		return errors.New("only web addresses, TCP ports and pings have a response time")
	}
	if svc.SlowMs < 0 || svc.SlowMs > MaxSlowMs {
		return errors.New("slow can be up to 5 minutes")
	}
	// A check gives up at the timeout, so it can't take longer and be up
	if svc.SlowMs >= svc.Timeout*1000 && svc.SlowMs > 0 {
		return fmt.Errorf("slow must be less than the timeout of %d seconds", svc.Timeout)
	}
	return checker.ValidateExpectations(svc.ExpectText, svc.StatusCodes, svc.Headers)
}

// Languages are those that the status page speaks, see
// frontend/src/lib/languages.ts
var Languages = []string{"en", "de", "es", "fr", "pt", "ar", "ur", "ja", "zh"}

// ValidateSite tells whether the status page can look like this
func ValidateSite(site models.Site) error {
	if utf8.RuneCountInString(site.Title) > 80 {
		return errors.New("the name can be 80 characters long")
	}
	if utf8.RuneCountInString(site.Description) > 300 {
		return errors.New("the description can be 300 characters long")
	}
	if site.Color != "" && !siteColor.MatchString(site.Color) {
		return errors.New("the color must look like #2563eb")
	}
	if site.Language != "" && !slices.Contains(Languages, site.Language) {
		return fmt.Errorf("the language must be one of %s, or empty for the one of each visitor", strings.Join(Languages, ", "))
	}
	if site.Homepage != "" {
		u, err := url.Parse(site.Homepage)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(site.Homepage) > 2048 {
			return errors.New("the website must be an address that starts with https:// or http://")
		}
	}
	return nil
}

// ChangeService saves the columns in updates and what follows from them. An
// address that is another one now is recorded as a change.
func ChangeService(db *gorm.DB, service models.Service, updates map[string]interface{}, now time.Time) error {
	address, hasAddress := updates["url"]
	kind, hasKind := updates["type"]
	record, hasRecord := updates["dns_record"]
	moved := (hasAddress && address != service.URL) || (hasKind && kind != service.Type) || (hasRecord && record != service.DNSRecord)
	if moved {
		// What was known about the old address says nothing about the new one
		updates["version"], updates["release_state"], updates["cert_expires_at"], updates["cert_warned"] = "", "", nil, 0
	}
	if hasKind && kind != service.Type && (kind == Heartbeat || service.Type == Heartbeat) {
		updates["last_ping_at"], updates["last_ping_problem"], updates["status"] = nil, "", "unknown"
		if kind != Heartbeat {
			updates["job_every"], updates["job_grace"], updates["ping_key"] = 0, 0, ""
		}
	}
	if limit, ok := updates["slow_ms"]; ok && limit != service.SlowMs {
		// Nobody needs to hear that it is fast again by another measure
		updates["slow_since"], updates["slow_warned_at"] = nil, nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.Service{}).Where("id = ?", service.ID).Updates(updates).Error; err != nil {
			return err
		}
		if !moved {
			return nil
		}
		if err := tx.Where("service_id = ?", service.ID).Delete(&models.ServicePlace{}).Error; err != nil {
			return err
		}
		return RecordChange(tx, service.ID, ChangeSettings, "Checked at another address", now)
	})
}
