package stack

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// S3 is a minimal client for the two calls CARE Seed needs from versitygw: make a bucket and set its
// policy. Care never makes buckets itself. Signed with AWS SigV4, path-style.
type S3 struct {
	Endpoint          string // http://127.0.0.1:7070
	AccessKey, Secret string
	Region            string
	HTTP              *http.Client
}

// EnsureBuckets makes Care's two buckets and lets anyone read the facility bucket (facility
// cover images are public links in Care).
func (s S3) EnsureBuckets(ctx context.Context) error {
	for _, b := range []string{PatientBucket, FacilityBucket} {
		if err := s.ensure(ctx, b); err != nil {
			return fmt.Errorf("bucket %s: %w", b, err)
		}
	}
	policy, _ := json.Marshal(map[string]any{
		"Version": "2012-10-17",
		"Statement": []any{map[string]any{
			"Effect": "Allow", "Principal": "*", "Action": []string{"s3:GetObject"},
			"Resource": []string{"arn:aws:s3:::" + FacilityBucket + "/*"},
		}},
	})
	if _, err := s.do(ctx, http.MethodPut, "/"+FacilityBucket, "policy=", policy, 204, 200); err != nil {
		return fmt.Errorf("bucket %s policy: %w", FacilityBucket, err)
	}
	return nil
}

func (s S3) ensure(ctx context.Context, bucket string) error {
	code, err := s.do(ctx, http.MethodHead, "/"+bucket, "", nil, 200, 404)
	if err != nil || code == 200 {
		return err
	}
	body := []byte(`<CreateBucketConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><LocationConstraint>` +
		s.Region + `</LocationConstraint></CreateBucketConfiguration>`)
	_, err = s.do(ctx, http.MethodPut, "/"+bucket, "", body, 200)
	return err
}

func (s S3) do(ctx context.Context, method, path, query string, body []byte, ok ...int) (int, error) {
	url := strings.TrimRight(s.Endpoint, "/") + path
	if query != "" {
		url += "?" + query
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	s.sign(req, path, query, body, time.Now().UTC())
	c := s.HTTP
	if c == nil {
		c = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	for _, code := range ok {
		if resp.StatusCode == code {
			return code, nil
		}
	}
	return resp.StatusCode, fmt.Errorf("%s %s: %s %s", method, path, resp.Status, strings.TrimSpace(string(msg)))
}

func (s S3) sign(req *http.Request, path, query string, body []byte, now time.Time) {
	amzDate := now.Format("20060102T150405Z")
	date := now.Format("20060102")
	sum := sha256.Sum256(body)
	payload := hex.EncodeToString(sum[:])
	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payload)
	signed := "host;x-amz-content-sha256;x-amz-date"
	canonical := strings.Join([]string{
		req.Method, path, query,
		"host:" + req.URL.Host + "\n" + "x-amz-content-sha256:" + payload + "\n" + "x-amz-date:" + amzDate + "\n",
		signed, payload,
	}, "\n")
	scope := date + "/" + s.Region + "/s3/aws4_request"
	h := sha256.Sum256([]byte(canonical))
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hex.EncodeToString(h[:])
	key := hmacSHA256([]byte("AWS4"+s.Secret), date)
	for _, part := range []string{s.Region, "s3", "aws4_request"} {
		key = hmacSHA256(key, part)
	}
	sig := hex.EncodeToString(hmacSHA256(key, toSign))
	req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		s.AccessKey, scope, signed, sig))
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}
