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
)

func TestFeedvalidatorMissingArgument(t *testing.T) {
	err := run([]string{"feedvalidator"})
	if err == nil {
		t.Fatal("expected feedvalidator to return a usage error when the feed path is missing")
	}
	if !strings.Contains(err.Error(), "usage: feedvalidator <feed XML>") {
		t.Errorf("error = %q, want usage error", err)
	}
}

func TestFeedvalidatorLocalErrorSkipsSuccess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.xml")
	err := run([]string{"feedvalidator", path})
	if err == nil {
		t.Fatal("expected feedvalidator to fail for a missing file")
	}
}

func TestFeedvalidatorRunValidSOAP(t *testing.T) {
	workDir := t.TempDir()
	feedPath := validFeedPath(t, workDir)
	server := startW3CStub(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, soapBody("true", "0", "1", "", "atom:link is recommended"))
	})
	t.Setenv("W3C_FEED_VALIDATOR_URL", server.URL)
	if err := run([]string{"feedvalidator", feedPath}); err != nil {
		t.Fatalf("valid feedvalidator run: %v", err)
	}
}

func TestFeedvalidatorRunW3CError(t *testing.T) {
	workDir := t.TempDir()
	feedPath := validFeedPath(t, workDir)
	server := startW3CStub(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, soapBody("false", "1", "0", "Missing description", ""))
	})
	t.Setenv("W3C_FEED_VALIDATOR_URL", server.URL)
	if err := run([]string{"feedvalidator", feedPath}); err == nil {
		t.Fatal("expected feedvalidator run to fail on W3C errors")
	}
}

func TestFeedvalidatorRunW3CUnreachable(t *testing.T) {
	workDir := t.TempDir()
	feedPath := validFeedPath(t, workDir)
	t.Setenv("W3C_FEED_VALIDATOR_URL", "http://127.0.0.1:1/")
	if err := run([]string{"feedvalidator", feedPath}); err != nil {
		t.Fatalf("local pass should continue when W3C is unreachable: %v", err)
	}
}

var (
	feedvalidatorBinaryOnce sync.Once
	feedvalidatorBinaryPath string
	feedvalidatorBinaryErr  error
	feedvalidatorBinaryLog  string
)

func buildFeedvalidatorBinary(t *testing.T) string {
	t.Helper()
	feedvalidatorBinaryOnce.Do(func() {
		dir, err := os.MkdirTemp("", "feedvalidator-bin-")
		if err != nil {
			feedvalidatorBinaryErr = err
			return
		}
		feedvalidatorBinaryPath = filepath.Join(dir, "feedvalidator")
		cmd := exec.Command("go", "build", "-o", feedvalidatorBinaryPath, ".")
		output, err := cmd.CombinedOutput()
		feedvalidatorBinaryLog = string(output)
		feedvalidatorBinaryErr = err
	})
	if feedvalidatorBinaryErr != nil {
		t.Fatalf("go build feedvalidator: %v\n%s", feedvalidatorBinaryErr, feedvalidatorBinaryLog)
	}
	return feedvalidatorBinaryPath
}

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func validFeedPath(t *testing.T, workDir string) string {
	t.Helper()
	src := filepath.Join(repoRoot(t), "test_data", "local-feed.xml")
	contents, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read local feed fixture: %v", err)
	}
	path := filepath.Join(workDir, "new_feed.xml")
	if err := os.WriteFile(path, contents, 0o644); err != nil {
		t.Fatalf("write feed fixture: %v", err)
	}
	return path
}

func soapBody(validity string, errorCount, warningCount string, errorText, warningText string) string {
	errorXML := ""
	if errorText != "" {
		errorXML = "<error><text>" + errorText + "</text></error>"
	}
	warningXML := ""
	if warningText != "" {
		warningXML = "<warning><text>" + warningText + "</text></warning>"
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<env:Envelope xmlns:env="http://www.w3.org/2003/05/soap-envelope">
<env:Body>
<m:feedvalidationresponse xmlns:m="http://www.w3.org/2005/10/feed-validator">
  <m:validity>` + validity + `</m:validity>
  <m:errorcount>` + errorCount + `</m:errorcount>
  <m:warningcount>` + warningCount + `</m:warningcount>
  <m:errorlist>` + errorXML + `</m:errorlist>
  <m:warninglist>` + warningXML + `</m:warninglist>
</m:feedvalidationresponse>
</env:Body>
</env:Envelope>`
}

func startW3CStub(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func feedvalidatorEnv(w3cURL string) []string {
	env := []string{}
	for _, item := range os.Environ() {
		if strings.HasPrefix(item, "W3C_FEED_VALIDATOR_URL=") ||
			strings.HasPrefix(item, "HTTP_PROXY=") ||
			strings.HasPrefix(item, "HTTPS_PROXY=") ||
			strings.HasPrefix(item, "http_proxy=") ||
			strings.HasPrefix(item, "https_proxy=") {
			continue
		}
		env = append(env, item)
	}
	env = append(env,
		"HTTP_PROXY=http://127.0.0.1:1",
		"HTTPS_PROXY=http://127.0.0.1:1",
		"http_proxy=http://127.0.0.1:1",
		"https_proxy=http://127.0.0.1:1",
		"NO_PROXY=127.0.0.1,localhost",
		"no_proxy=127.0.0.1,localhost",
	)
	if w3cURL != "" {
		env = append(env, "W3C_FEED_VALIDATOR_URL="+w3cURL)
	}
	return env
}

func runFeedvalidatorBinary(t *testing.T, bin, workDir, feedPath, w3cURL string) (string, error) {
	t.Helper()
	cmd := exec.Command(bin, feedPath)
	cmd.Dir = workDir
	cmd.Env = feedvalidatorEnv(w3cURL)
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func TestFeedvalidatorBinaryMissingFile(t *testing.T) {
	bin := buildFeedvalidatorBinary(t)
	workDir := t.TempDir()
	output, err := runFeedvalidatorBinary(t, bin, workDir, "missing.xml", "http://127.0.0.1:1/")
	if err == nil {
		t.Fatalf("expected feedvalidator to fail for a missing file\n%s", output)
	}
	if !strings.Contains(output, "does not exist") {
		t.Errorf("output = %q, want missing file error", output)
	}
}

func TestFeedvalidatorBinaryValidFeedAndSOAP(t *testing.T) {
	bin := buildFeedvalidatorBinary(t)
	workDir := t.TempDir()
	feedPath := validFeedPath(t, workDir)
	server := startW3CStub(t, func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		if r.Form.Get("output") != "soap12" || r.Form.Get("manual") != "1" {
			t.Errorf("form = %v, want soap12 and manual=1", r.Form)
		}
		if !strings.Contains(r.Form.Get("rawdata"), "<rss") {
			t.Errorf("rawdata is missing the feed XML")
		}
		_, _ = io.WriteString(w, soapBody("true", "0", "1", "", "atom:link is recommended"))
	})

	output, err := runFeedvalidatorBinary(t, bin, workDir, feedPath, server.URL)
	if err != nil {
		t.Fatalf("valid feedvalidator command: %v\n%s", err, output)
	}
	if !strings.Contains(output, "W3C Feed Validator warning: atom:link is recommended") {
		t.Errorf("output = %q, want the W3C warning", output)
	}
}

func TestFeedvalidatorBinaryW3CErrorFails(t *testing.T) {
	bin := buildFeedvalidatorBinary(t)
	workDir := t.TempDir()
	feedPath := validFeedPath(t, workDir)
	server := startW3CStub(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, soapBody("false", "1", "0", "Missing channel element: description", ""))
	})

	output, err := runFeedvalidatorBinary(t, bin, workDir, feedPath, server.URL)
	if err == nil {
		t.Fatalf("expected feedvalidator to fail on W3C errors\n%s", output)
	}
	if !strings.Contains(output, "W3C Feed Validator error: Missing channel element: description") {
		t.Errorf("output = %q, want the W3C error", output)
	}
}

func TestFeedvalidatorBinaryW3COutageFallsBack(t *testing.T) {
	bin := buildFeedvalidatorBinary(t)
	workDir := t.TempDir()
	feedPath := validFeedPath(t, workDir)
	server := startW3CStub(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html><body><h1>System intrusion</h1></body></html>")
	})

	output, err := runFeedvalidatorBinary(t, bin, workDir, feedPath, server.URL)
	if err != nil {
		t.Fatalf("local pass should continue when W3C is unreachable: %v\n%s", err, output)
	}
	if !strings.Contains(output, "W3C Feed Validator could not be reached") {
		t.Errorf("output = %q, want the unreachable warning", output)
	}
}

func TestFeedvalidatorBinaryHTTPErrorFallsBack(t *testing.T) {
	bin := buildFeedvalidatorBinary(t)
	workDir := t.TempDir()
	feedPath := validFeedPath(t, workDir)
	server := startW3CStub(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusBadGateway)
	})

	output, err := runFeedvalidatorBinary(t, bin, workDir, feedPath, server.URL)
	if err != nil {
		t.Fatalf("local pass should continue after a W3C HTTP error: %v\n%s", err, output)
	}
	if !strings.Contains(output, "W3C Feed Validator could not be reached") {
		t.Errorf("output = %q, want the unreachable warning", output)
	}
}

func TestFeedvalidatorBinaryInvalidXMLFails(t *testing.T) {
	bin := buildFeedvalidatorBinary(t)
	workDir := t.TempDir()
	feedPath := filepath.Join(workDir, "new_feed.xml")
	if err := os.WriteFile(feedPath, []byte("<rss>"), 0o644); err != nil {
		t.Fatalf("write invalid feed: %v", err)
	}

	called := false
	server := startW3CStub(t, func(w http.ResponseWriter, r *http.Request) {
		called = true
		_, _ = io.WriteString(w, soapBody("true", "0", "0", "", ""))
	})

	output, err := runFeedvalidatorBinary(t, bin, workDir, feedPath, server.URL)
	if err == nil {
		t.Fatalf("expected feedvalidator to fail on invalid XML\n%s", output)
	}
	if called {
		t.Fatal("invalid XML should skip the W3C request")
	}
}

func TestFeedvalidatorBinaryUsage(t *testing.T) {
	bin := buildFeedvalidatorBinary(t)
	cmd := exec.Command(bin)
	output, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected feedvalidator to fail with no arguments\n%s", output)
	}
	if !strings.Contains(string(output), "usage: feedvalidator <feed XML>") {
		t.Errorf("output = %q, want usage error", output)
	}
}
