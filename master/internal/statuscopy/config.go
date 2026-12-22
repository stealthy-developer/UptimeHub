// Package statuscopy keeps a copy of the public status page somewhere else, so
// that people can still read it while the UptimeHub server is down. The copy
// is one page that needs nothing from the server: it is put in a bucket of any
// storage service that speaks the S3 protocol, or in a folder.
package statuscopy

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Config is where the copy goes. It is off when To is empty.
type Config struct {
	// To is s3://bucket, s3://bucket/folder, s3://bucket/page.html or the
	// absolute path of a folder or page on this server
	To string
	// Endpoint is the storage service's address; empty is Amazon S3
	Endpoint  string
	Region    string
	KeyID     string
	SecretKey string
	// URL is where people open the copy. Empty leaves out the link on the
	// status page, and nobody checks that the copy can be read there.
	URL string
	// Interval is the time between two copies
	Interval time.Duration
}

// On reports whether a copy is wanted
func (c Config) On() bool { return c.To != "" }

// Validate finds settings that can't work
func (c Config) Validate() error {
	if !c.On() {
		return nil
	}
	if c.Interval < 10*time.Second {
		return errors.New("STATUS_COPY_INTERVAL must be 10 seconds or more")
	}
	if c.URL != "" && !isWebAddress(c.URL) {
		return fmt.Errorf("STATUS_COPY_URL must start with https:// or http://, not %q", c.URL)
	}
	_, _, err := c.target()
	return err
}

// target is somewhere to put the page
type target interface {
	put(ctx context.Context, page []byte) error
}

// target returns where to put the page, and the name of that place for people
// who can sign in
func (c Config) target() (to target, place string, err error) {
	if filepath.IsAbs(c.To) {
		file := withPage(c.To)
		return folder{file: file}, file, nil
	}
	rest, ok := strings.CutPrefix(c.To, "s3://")
	if !ok {
		return nil, "", fmt.Errorf("STATUS_COPY_TO must be s3://bucket or the full path of a folder, not %q", c.To)
	}
	bucket, key, _ := strings.Cut(rest, "/")
	if bucket == "" || strings.ContainsAny(bucket, "?#@: ") {
		return nil, "", fmt.Errorf("STATUS_COPY_TO has no valid bucket name: %q", c.To)
	}
	if c.KeyID == "" || c.SecretKey == "" {
		return nil, "", errors.New("STATUS_COPY_TO needs STATUS_COPY_ACCESS_KEY_ID and STATUS_COPY_SECRET_ACCESS_KEY")
	}
	region := c.Region
	if region == "" {
		region = "us-east-1" // Cloudflare R2 and Google take it too
	}
	endpoint := strings.TrimRight(c.Endpoint, "/")
	if endpoint == "" {
		endpoint = "https://s3." + region + ".amazonaws.com"
	}
	if !isWebAddress(endpoint) {
		return nil, "", fmt.Errorf("STATUS_COPY_ENDPOINT must start with https:// or http://, not %q", c.Endpoint)
	}
	base, _ := url.Parse(endpoint)
	if base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, "", errors.New("STATUS_COPY_ENDPOINT must be only the address of the storage service")
	}
	key = strings.TrimPrefix(withPage("/"+key), "/")
	return &bucketTarget{
		endpoint: base,
		bucket:   bucket,
		key:      key,
		signer:   signer{keyID: c.KeyID, secret: c.SecretKey, region: region},
	}, "s3://" + bucket + "/" + key + " at " + base.Host, nil
}

// withPage adds the page's name to a folder
func withPage(place string) string {
	if ext := strings.ToLower(path.Ext(place)); ext == ".html" || ext == ".htm" {
		return place
	}
	return strings.TrimRight(place, "/") + "/index.html"
}

func isWebAddress(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}
