package statuscopy

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// folder keeps the page in a file on this server: a mounted share, or a
// folder that something else sends on
type folder struct{ file string }

func (f folder) String() string { return f.file }

func (f folder) put(_ context.Context, page []byte) error {
	// Written next to it first, so that nobody ever gets half a page
	next := filepath.Join(filepath.Dir(f.file), "."+filepath.Base(f.file)+".new")
	if err := os.WriteFile(next, page, 0o644); err != nil { //nolint:gosec // G306: a public page, which a web server of another user reads
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("the folder %s is not there", filepath.Dir(f.file))
		}
		return err
	}
	return os.Rename(next, f.file)
}

// bucketTarget keeps the page in a bucket of a storage service that speaks the
// S3 protocol
type bucketTarget struct {
	endpoint *url.URL
	bucket   string
	key      string
	signer   signer
}

func (b *bucketTarget) String() string {
	return "s3://" + b.bucket + "/" + b.key + " at " + b.endpoint.Host
}

// storage has no redirects: a storage service that sends one means another
// region, and the signature would be wrong there
var storage = &http.Client{
	Timeout:       20 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (b *bucketTarget) put(ctx context.Context, page []byte) error {
	address := *b.endpoint
	address.Path += "/" + b.bucket + "/" + b.key
	address.RawPath = escapePath(address.Path)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, address.String(), bytes.NewReader(page))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "text/html; charset=utf-8")
	// Short: a cache in front must not keep an old page for long
	req.Header.Set("Cache-Control", "public, max-age=30")
	b.signer.sign(req, page, time.Now())

	res, err := storage.Do(req)
	if err != nil {
		var where *url.Error
		if errors.As(err, &where) {
			err = where.Err
		}
		return fmt.Errorf("%s can't be reached: %w", b.endpoint.Host, err)
	}
	defer res.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if res.StatusCode/100 == 2 {
		return nil
	}
	return storageError(res.StatusCode, answer)
}

// hints say what to do about the usual mistakes
var hints = map[string]string{
	"AccessDenied":                 "The key may not write to this bucket.",
	"NoSuchBucket":                 "Create the bucket first, or check its name.",
	"InvalidAccessKeyId":           "Check the access key ID.",
	"SignatureDoesNotMatch":        "Check the secret access key.",
	"RequestTimeTooSkewed":         "The clock of this server is wrong.",
	"AuthorizationHeaderMalformed": "Check the region.",
	"PermanentRedirect":            "Check the region and the endpoint.",
	"TemporaryRedirect":            "Check the region and the endpoint.",
}

// storageError names what the storage service didn't like. Only the code and
// the message of its answer: the rest can hold the access key.
func storageError(status int, answer []byte) error {
	var said struct {
		Code    string
		Message string
	}
	_ = xml.Unmarshal(answer, &said)
	text := fmt.Sprintf("the storage service answered %d", status)
	if said.Code != "" {
		text += " " + said.Code
	}
	if hint := hints[said.Code]; hint != "" {
		return errors.New(text + ". " + hint)
	}
	if said.Message != "" {
		text += ": " + said.Message
	}
	return errors.New(text)
}

// signer signs requests with AWS Signature Version 4
type signer struct{ keyID, secret, region string }

// sign adds the Authorization header. It covers every header that is set.
// https://docs.aws.amazon.com/AmazonS3/latest/API/sig-v4-header-based-auth.html
func (s signer) sign(req *http.Request, body []byte, now time.Time) {
	stamp := now.UTC().Format("20060102T150405Z")
	hash := hexHash(body)
	req.Header.Set("X-Amz-Date", stamp)
	req.Header.Set("X-Amz-Content-Sha256", hash)

	values := map[string]string{"host": req.URL.Host}
	names := []string{"host"}
	for name, value := range req.Header {
		lower := strings.ToLower(name)
		values[lower] = strings.TrimSpace(strings.Join(value, ","))
		names = append(names, lower)
	}
	sort.Strings(names)
	var headers strings.Builder
	for _, name := range names {
		headers.WriteString(name + ":" + values[name] + "\n")
	}
	signed := strings.Join(names, ";")

	canonical := strings.Join([]string{req.Method, req.URL.EscapedPath(), req.URL.RawQuery, headers.String(), signed, hash}, "\n")
	scope := stamp[:8] + "/" + s.region + "/s3/aws4_request"
	toSign := strings.Join([]string{"AWS4-HMAC-SHA256", stamp, scope, hexHash([]byte(canonical))}, "\n")

	key := []byte("AWS4" + s.secret)
	for _, part := range []string{stamp[:8], s.region, "s3", "aws4_request", toSign} {
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(part))
		key = mac.Sum(nil)
	}
	req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s,SignedHeaders=%s,Signature=%s",
		s.keyID, scope, signed, hex.EncodeToString(key)))
}

func hexHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// escapePath encodes a path the way the signature wants it, which is stricter
// than Go's own encoding
func escapePath(p string) string {
	var out strings.Builder
	for _, b := range []byte(p) {
		switch {
		case b >= 'a' && b <= 'z', b >= 'A' && b <= 'Z', b >= '0' && b <= '9', strings.IndexByte("-_.~/", b) >= 0:
			out.WriteByte(b)
		default:
			fmt.Fprintf(&out, "%%%02X", b)
		}
	}
	return out.String()
}
