package aws

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/credentials"
	"github.com/aws/aws-sdk-go/aws/session"
)

func stubSession(t *testing.T, endpoint string) *session.Session {
	t.Helper()
	sess, err := session.NewSession(&aws.Config{
		Region:           aws.String("eu-central-1"),
		Endpoint:         aws.String(endpoint),
		Credentials:      credentials.NewStaticCredentials("AKID", "SECRET", "TOKEN"),
		DisableSSL:       aws.Bool(true),
		S3ForcePathStyle: aws.Bool(true),
		MaxRetries:       aws.Int(0),
	})
	if err != nil {
		t.Fatalf("create stub session: %v", err)
	}
	return sess
}

func TestGetSessionIgnoresRegionArgument(t *testing.T) {
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	t.Setenv("AWS_ACCESS_KEY_ID", "testing")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "testing")
	t.Setenv("AWS_ENDPOINT_URL", "")

	sess, err := GetSession("us-west-2")
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if sess == nil {
		t.Fatal("expected GetSession to return a session")
	}
	if got := aws.StringValue(sess.Config.Region); got != "eu-central-1" {
		t.Errorf("session region = %q, want eu-central-1 even when the argument is us-west-2", got)
	}
}

func TestGetSessionUsesDefaultAWSWhenOverrideUnset(t *testing.T) {
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	t.Setenv("AWS_ACCESS_KEY_ID", "testing")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "testing")
	t.Setenv("AWS_ENDPOINT_URL", "")

	sess, err := GetSession("eu-central-1")
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if sess == nil {
		t.Fatal("expected GetSession to return a session")
	}
	if got := aws.StringValue(sess.Config.Endpoint); got != "" {
		t.Errorf("session endpoint = %q, want the default AWS endpoint when AWS_ENDPOINT_URL is unset", got)
	}
	if aws.BoolValue(sess.Config.DisableSSL) {
		t.Error("DisableSSL = true, want the default AWS session to keep SSL enabled")
	}
	if aws.BoolValue(sess.Config.S3ForcePathStyle) {
		t.Error("S3ForcePathStyle = true, want the default AWS session to keep virtual-hosted-style addressing")
	}
}

func TestGetSessionUsesAWSEndpointURLWhenSet(t *testing.T) {
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	t.Setenv("AWS_ACCESS_KEY_ID", "testing")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "testing")
	t.Setenv("AWS_ENDPOINT_URL", "http://127.0.0.1:9")

	sess, err := GetSession("eu-central-1")
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if got := aws.StringValue(sess.Config.Endpoint); got != "http://127.0.0.1:9" {
		t.Errorf("session endpoint = %q, want AWS_ENDPOINT_URL", got)
	}
	if !aws.BoolValue(sess.Config.DisableSSL) {
		t.Error("DisableSSL = false, want SSL disabled for an http:// override")
	}
	if !aws.BoolValue(sess.Config.S3ForcePathStyle) {
		t.Error("S3ForcePathStyle = false, want path-style addressing for a custom endpoint")
	}
}

func TestGetSessionKeepsSSLForHTTPSEndpointOverride(t *testing.T) {
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	t.Setenv("AWS_ACCESS_KEY_ID", "testing")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "testing")
	t.Setenv("AWS_ENDPOINT_URL", "https://127.0.0.1:9")

	sess, err := GetSession("eu-central-1")
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if got := aws.StringValue(sess.Config.Endpoint); got != "https://127.0.0.1:9" {
		t.Errorf("session endpoint = %q, want AWS_ENDPOINT_URL", got)
	}
	if aws.BoolValue(sess.Config.DisableSSL) {
		t.Error("DisableSSL = true, want SSL kept for an https:// override")
	}
}

func TestUploadFileSendsCurrentRequestFields(t *testing.T) {
	contents := []byte("episode-bytes")
	uploadPath := filepath.Join(t.TempDir(), "episode.mp3")
	if err := os.WriteFile(uploadPath, contents, 0o644); err != nil {
		t.Fatalf("write upload fixture: %v", err)
	}

	var gotMethod, gotPath, gotACL, gotContentType, gotDisposition, gotEncryption string
	var gotBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotACL = r.Header.Get("X-Amz-Acl")
		gotContentType = r.Header.Get("Content-Type")
		gotDisposition = r.Header.Get("Content-Disposition")
		gotEncryption = r.Header.Get("X-Amz-Server-Side-Encryption")
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read upload body: %v", err)
		}
		gotBody = body
		w.Header().Set("ETag", `"stub-etag"`)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	err := UploadFile(
		stubSession(t, server.URL),
		uploadPath,
		"mypodcast-episodes",
		"podcast/mypodcast-1.mp3",
	)
	if err != nil {
		t.Fatalf("UploadFile: %v", err)
	}

	if gotMethod != http.MethodPut {
		t.Errorf("method = %s, want PUT", gotMethod)
	}
	if gotPath != "/mypodcast-episodes/podcast/mypodcast-1.mp3" {
		t.Errorf("path = %q, want bucket and key in the stubbed S3 path", gotPath)
	}
	if gotACL != "private" {
		t.Errorf("ACL = %q, want private", gotACL)
	}
	wantContentType := http.DetectContentType(contents)
	if gotContentType != wantContentType {
		t.Errorf("content type = %q, want %q", gotContentType, wantContentType)
	}
	if gotDisposition != "attachment" {
		t.Errorf("content disposition = %q, want attachment", gotDisposition)
	}
	if gotEncryption != "AES256" {
		t.Errorf("server-side encryption = %q, want AES256", gotEncryption)
	}
	if string(gotBody) != string(contents) {
		t.Errorf("uploaded body = %q, want %q", gotBody, contents)
	}
}

func TestUploadFileMissingLocalFile(t *testing.T) {
	err := UploadFile(
		stubSession(t, "http://127.0.0.1:1"),
		filepath.Join(t.TempDir(), "missing.mp3"),
		"mypodcast-episodes",
		"podcast/missing.mp3",
	)
	if err == nil {
		t.Fatal("expected UploadFile to fail for a missing local file")
	}
}

func TestCreateInvalidationRequestSendsDistributionAndPath(t *testing.T) {
	var gotMethod, gotPath, gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read invalidation body: %v", err)
		}
		gotBody = string(body)
		w.Header().Set("Content-Type", "text/xml")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`<?xml version="1.0"?>
<Invalidation>
  <Id>ISTUB</Id>
  <Status>InProgress</Status>
  <CreateTime>2026-12-21T05:26:27.000Z</CreateTime>
  <InvalidationBatch>
    <Paths>
      <Quantity>1</Quantity>
      <Items><Path>/feed.xml</Path></Items>
    </Paths>
    <CallerReference>appu-stub</CallerReference>
  </InvalidationBatch>
</Invalidation>`))
	}))
	t.Cleanup(server.Close)

	err := CreateInvalidationRequest(
		stubSession(t, server.URL),
		"EDIST123",
		"/feed.xml",
	)
	if err != nil {
		t.Fatalf("CreateInvalidationRequest: %v", err)
	}

	if gotMethod != http.MethodPost {
		t.Errorf("method = %s, want POST", gotMethod)
	}
	if gotPath != "/2020-05-31/distribution/EDIST123/invalidation" {
		t.Errorf("path = %q, want the distribution ID in the CloudFront path", gotPath)
	}
	if !strings.Contains(gotBody, "<Path>/feed.xml</Path>") {
		t.Errorf("invalidation body does not contain path /feed.xml:\n%s", gotBody)
	}
	if !strings.Contains(gotBody, "<Quantity>1</Quantity>") {
		t.Errorf("invalidation body does not contain quantity 1:\n%s", gotBody)
	}
	if !strings.Contains(gotBody, "appu-") {
		t.Errorf("invalidation body does not contain the current caller reference prefix:\n%s", gotBody)
	}
}
