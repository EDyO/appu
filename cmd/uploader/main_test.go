package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/EDyO/appu/pkg/appu"
	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/session"
	"gopkg.in/yaml.v2"
)

func TestUploaderMissingArguments(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected uploader to panic when required arguments are missing")
		}
	}()

	_ = run([]string{"uploader"})
}

func TestUploaderConfigLoadFailure(t *testing.T) {
	err := run([]string{
		"uploader",
		"new_feed.xml",
		"feed.xml",
		filepath.Join(t.TempDir(), "missing.yaml"),
	})
	if err == nil {
		t.Fatal("expected uploader to fail when the episode YAML cannot be loaded")
	}
	if !strings.Contains(err.Error(), "Error loading config file:") {
		t.Errorf("error = %q, want config load failure", err)
	}
}

func TestUploaderSuccessUsesCurrentUploadAndInvalidationFields(t *testing.T) {
	t.Chdir(t.TempDir())

	cfg := appu.Config{
		Bucket:         "mypodcast-episodes",
		DistributionID: "EDIST123",
	}
	configYAML, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal episode YAML: %v", err)
	}
	if err := os.WriteFile("episode.yaml", configYAML, 0o644); err != nil {
		t.Fatalf("write episode YAML: %v", err)
	}
	if err := os.WriteFile("new_feed.xml", []byte("<rss></rss>"), 0o644); err != nil {
		t.Fatalf("write feed file: %v", err)
	}

	originalGetSession := getSession
	originalUploadFile := uploadFile
	originalCreateInvalidation := createInvalidation
	var gotRegion, gotUploadFile, gotBucket, gotKey, gotDistribution, gotPattern string
	getSession = func(region string) (*session.Session, error) {
		gotRegion = region
		return session.NewSession(&aws.Config{Region: aws.String("eu-central-1")})
	}
	uploadFile = func(_ *session.Session, uploadFileDir, bucket, destinationKey string) error {
		gotUploadFile = uploadFileDir
		gotBucket = bucket
		gotKey = destinationKey
		return nil
	}
	createInvalidation = func(_ *session.Session, distribution, pattern string) error {
		gotDistribution = distribution
		gotPattern = pattern
		return nil
	}
	t.Cleanup(func() {
		getSession = originalGetSession
		uploadFile = originalUploadFile
		createInvalidation = originalCreateInvalidation
	})

	if err := run([]string{"uploader", "new_feed.xml", "feed.xml", "episode.yaml"}); err != nil {
		t.Fatalf("uploader success path: %v", err)
	}

	if gotRegion != "eu-central-1" {
		t.Errorf("session region = %q, want eu-central-1", gotRegion)
	}
	if gotUploadFile != "new_feed.xml" {
		t.Errorf("upload file = %q, want new_feed.xml", gotUploadFile)
	}
	if gotBucket != "mypodcast-episodes" {
		t.Errorf("bucket = %q, want mypodcast-episodes", gotBucket)
	}
	if gotKey != "feed.xml" {
		t.Errorf("destination key = %q, want feed.xml", gotKey)
	}
	if gotDistribution != "EDIST123" {
		t.Errorf("distribution = %q, want EDIST123", gotDistribution)
	}
	if gotPattern != "/feed.xml" {
		t.Errorf("invalidation path = %q, want /feed.xml", gotPattern)
	}
}

var (
	uploaderBinaryOnce sync.Once
	uploaderBinaryPath string
	uploaderBinaryErr  error
	uploaderBinaryLog  string
)

func buildUploaderBinary(t *testing.T) string {
	t.Helper()
	uploaderBinaryOnce.Do(func() {
		dir, err := os.MkdirTemp("", "uploader-bin-")
		if err != nil {
			uploaderBinaryErr = err
			return
		}
		uploaderBinaryPath = filepath.Join(dir, "uploader")
		cmd := exec.Command("go", "build", "-o", uploaderBinaryPath, ".")
		output, err := cmd.CombinedOutput()
		uploaderBinaryLog = string(output)
		uploaderBinaryErr = err
	})
	if uploaderBinaryErr != nil {
		t.Fatalf("go build uploader: %v\n%s", uploaderBinaryErr, uploaderBinaryLog)
	}
	return uploaderBinaryPath
}

type awsStubCapture struct {
	mu                 sync.Mutex
	s3Method           string
	s3Path             string
	s3Body             []byte
	cloudFrontMethod   string
	cloudFrontPath     string
	cloudFrontBody     string
	unexpectedRequests []string
}

func startAWSStub(t *testing.T) (*httptest.Server, *awsStubCapture) {
	t.Helper()
	capture := &awsStubCapture{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read stub request body: %v", err)
		}

		capture.mu.Lock()
		defer capture.mu.Unlock()

		switch {
		case r.Method == http.MethodPut:
			capture.s3Method = r.Method
			capture.s3Path = r.URL.Path
			capture.s3Body = append([]byte(nil), body...)
			w.Header().Set("ETag", `"stub-etag"`)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/invalidation"):
			capture.cloudFrontMethod = r.Method
			capture.cloudFrontPath = r.URL.Path
			capture.cloudFrontBody = string(body)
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
		default:
			capture.unexpectedRequests = append(
				capture.unexpectedRequests,
				r.Method+" "+r.URL.Path,
			)
			http.Error(w, "unexpected stub request", http.StatusBadRequest)
		}
	}))
	t.Cleanup(server.Close)
	return server, capture
}

func writeUploaderFixtures(t *testing.T, workDir, feedBody string) {
	t.Helper()
	cfg := appu.Config{
		Bucket:         "mypodcast-episodes",
		DistributionID: "EDIST123",
	}
	configYAML, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal episode YAML: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "mypodcast-XX.yaml"), configYAML, 0o644); err != nil {
		t.Fatalf("write episode YAML: %v", err)
	}
	if feedBody == "" {
		return
	}
	if err := os.WriteFile(filepath.Join(workDir, "new_feed.xml"), []byte(feedBody), 0o644); err != nil {
		t.Fatalf("write feed file: %v", err)
	}
}

func skipInheritedEnv(item string) bool {
	for _, prefix := range []string{
		"AWS_ENDPOINT_URL=",
		"AWS_ACCESS_KEY_ID=",
		"AWS_SECRET_ACCESS_KEY=",
		"AWS_SESSION_TOKEN=",
		"AWS_PROFILE=",
		"AWS_SHARED_CREDENTIALS_FILE=",
		"AWS_CONFIG_FILE=",
		"HTTP_PROXY=",
		"HTTPS_PROXY=",
		"http_proxy=",
		"https_proxy=",
		"NO_PROXY=",
		"no_proxy=",
	} {
		if strings.HasPrefix(item, prefix) {
			return true
		}
	}
	return false
}

func uploaderEnv(endpoint string) []string {
	env := []string{}
	for _, item := range os.Environ() {
		if skipInheritedEnv(item) {
			continue
		}
		env = append(env, item)
	}
	env = append(env,
		"AWS_ACCESS_KEY_ID=testing",
		"AWS_SECRET_ACCESS_KEY=testing",
		"AWS_EC2_METADATA_DISABLED=true",
		"AWS_REGION=eu-central-1",
		"HTTP_PROXY=http://127.0.0.1:1",
		"HTTPS_PROXY=http://127.0.0.1:1",
		"http_proxy=http://127.0.0.1:1",
		"https_proxy=http://127.0.0.1:1",
		"NO_PROXY=127.0.0.1,localhost",
		"no_proxy=127.0.0.1,localhost",
	)
	if endpoint != "" {
		env = append(env, "AWS_ENDPOINT_URL="+endpoint)
	}
	return env
}

func runUploaderBinary(t *testing.T, bin, workDir string, env []string) (string, error) {
	t.Helper()
	cmd := exec.Command(bin, "new_feed.xml", "feed.xml", "mypodcast-XX.yaml")
	cmd.Dir = workDir
	cmd.Env = env
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func writeNamedProfileCredentials(t *testing.T, home, profile string) string {
	t.Helper()
	awsDir := filepath.Join(home, ".aws")
	if err := os.MkdirAll(awsDir, 0o755); err != nil {
		t.Fatalf("create credentials directory: %v", err)
	}
	path := filepath.Join(awsDir, "credentials")
	contents := "[" + profile + "]\naws_access_key_id = testing\naws_secret_access_key = testing\n"
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write credentials file: %v", err)
	}
	return path
}

func uploaderProfileEnv(endpoint, home, profile, credentialsFile string) []string {
	env := []string{}
	for _, item := range os.Environ() {
		if skipInheritedEnv(item) || strings.HasPrefix(item, "HOME=") {
			continue
		}
		env = append(env, item)
	}
	env = append(env,
		"HOME="+home,
		"AWS_PROFILE="+profile,
		"AWS_SHARED_CREDENTIALS_FILE="+credentialsFile,
		"AWS_EC2_METADATA_DISABLED=true",
		"AWS_REGION=eu-central-1",
		"HTTP_PROXY=http://127.0.0.1:1",
		"HTTPS_PROXY=http://127.0.0.1:1",
		"http_proxy=http://127.0.0.1:1",
		"https_proxy=http://127.0.0.1:1",
		"NO_PROXY=127.0.0.1,localhost",
		"no_proxy=127.0.0.1,localhost",
	)
	if endpoint != "" {
		env = append(env, "AWS_ENDPOINT_URL="+endpoint)
	}
	return env
}

func assertUploaderStubUpload(t *testing.T, capture *awsStubCapture, feedBody string) {
	t.Helper()
	capture.mu.Lock()
	defer capture.mu.Unlock()

	if len(capture.unexpectedRequests) != 0 {
		t.Errorf("unexpected stub requests: %v", capture.unexpectedRequests)
	}
	if capture.s3Method != http.MethodPut {
		t.Errorf("S3 method = %q, want PUT", capture.s3Method)
	}
	if capture.s3Path != "/mypodcast-episodes/feed.xml" {
		t.Errorf("S3 path = %q, want bucket mypodcast-episodes and key feed.xml", capture.s3Path)
	}
	if string(capture.s3Body) != feedBody {
		t.Errorf("S3 body = %q, want %q", capture.s3Body, feedBody)
	}
	if capture.cloudFrontMethod != http.MethodPost {
		t.Errorf("CloudFront method = %q, want POST", capture.cloudFrontMethod)
	}
	if capture.cloudFrontPath != "/2020-05-31/distribution/EDIST123/invalidation" {
		t.Errorf("CloudFront path = %q, want distribution ID EDIST123", capture.cloudFrontPath)
	}
	if !strings.Contains(capture.cloudFrontBody, "<Path>/feed.xml</Path>") {
		t.Errorf("invalidation body does not contain path /feed.xml:\n%s", capture.cloudFrontBody)
	}
}

func TestUploaderBinaryUploadsFeedAndInvalidatesAgainstLocalStub(t *testing.T) {
	bin := buildUploaderBinary(t)
	server, capture := startAWSStub(t)
	workDir := t.TempDir()
	feedBody := "<rss><channel><title>My Podcast</title></channel></rss>"
	writeUploaderFixtures(t, workDir, feedBody)

	output, err := runUploaderBinary(t, bin, workDir, uploaderEnv(server.URL))
	if err != nil {
		t.Fatalf("documented uploader command: %v\n%s", err, output)
	}

	assertUploaderStubUpload(t, capture, feedBody)
}

func TestUploaderBinaryUploadsWithNamedCredentialsProfile(t *testing.T) {
	bin := buildUploaderBinary(t)
	server, capture := startAWSStub(t)
	workDir := t.TempDir()
	feedBody := "<rss><channel><title>My Podcast</title></channel></rss>"
	writeUploaderFixtures(t, workDir, feedBody)

	home := t.TempDir()
	credentialsFile := writeNamedProfileCredentials(t, home, "appu")
	output, err := runUploaderBinary(
		t,
		bin,
		workDir,
		uploaderProfileEnv(server.URL, home, "appu", credentialsFile),
	)
	if err != nil {
		t.Fatalf("uploader with AWS_PROFILE and named credentials profile: %v\n%s", err, output)
	}

	assertUploaderStubUpload(t, capture, feedBody)
}

func TestUploaderBinaryMissingFeedFile(t *testing.T) {
	bin := buildUploaderBinary(t)
	server, capture := startAWSStub(t)
	workDir := t.TempDir()
	writeUploaderFixtures(t, workDir, "")

	output, err := runUploaderBinary(t, bin, workDir, uploaderEnv(server.URL))
	if err == nil {
		t.Fatalf("expected uploader to fail for a missing feed file\n%s", output)
	}

	capture.mu.Lock()
	defer capture.mu.Unlock()
	if capture.s3Path != "" || capture.cloudFrontPath != "" {
		t.Errorf("stub received requests for a missing feed file: s3=%q cloudfront=%q", capture.s3Path, capture.cloudFrontPath)
	}
}

func TestUploaderBinaryMissingEpisodeYAML(t *testing.T) {
	bin := buildUploaderBinary(t)
	server, capture := startAWSStub(t)
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "new_feed.xml"), []byte("<rss></rss>"), 0o644); err != nil {
		t.Fatalf("write feed file: %v", err)
	}

	output, err := runUploaderBinary(t, bin, workDir, uploaderEnv(server.URL))
	if err == nil {
		t.Fatalf("expected uploader to fail for a missing episode YAML\n%s", output)
	}
	if !strings.Contains(output, "Error loading config file:") {
		t.Errorf("output = %q, want config load failure", output)
	}

	capture.mu.Lock()
	defer capture.mu.Unlock()
	if capture.s3Path != "" || capture.cloudFrontPath != "" {
		t.Errorf("stub received requests for a missing episode YAML: s3=%q cloudfront=%q", capture.s3Path, capture.cloudFrontPath)
	}
}

func TestUploaderBinaryUnsetOverrideKeepsDefaultAWSSession(t *testing.T) {
	bin := buildUploaderBinary(t)
	_, capture := startAWSStub(t)
	workDir := t.TempDir()
	writeUploaderFixtures(t, workDir, "")

	output, err := runUploaderBinary(t, bin, workDir, uploaderEnv(""))
	if err == nil {
		t.Fatalf("expected uploader to fail for a missing feed file without the endpoint override\n%s", output)
	}

	capture.mu.Lock()
	defer capture.mu.Unlock()
	if capture.s3Path != "" || capture.cloudFrontPath != "" {
		t.Errorf("unset AWS_ENDPOINT_URL still sent requests to the local stub: s3=%q cloudfront=%q", capture.s3Path, capture.cloudFrontPath)
	}
}
