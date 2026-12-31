package appu

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func soapResponse(validity string, errorCount, warningCount int, errors, warnings []string) string {
	var errorList strings.Builder
	for _, message := range errors {
		errorList.WriteString("<error><text>")
		errorList.WriteString(message)
		errorList.WriteString("</text></error>")
	}
	var warningList strings.Builder
	for _, message := range warnings {
		warningList.WriteString("<warning><text>")
		warningList.WriteString(message)
		warningList.WriteString("</text></warning>")
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<env:Envelope xmlns:env="http://www.w3.org/2003/05/soap-envelope">
<env:Body>
<m:feedvalidationresponse xmlns:m="http://www.w3.org/2005/10/feed-validator">
  <m:validity>` + validity + `</m:validity>
  <m:errors>
    <m:errorcount>` + strconv.Itoa(errorCount) + `</m:errorcount>
    <m:errorlist>` + errorList.String() + `</m:errorlist>
  </m:errors>
  <m:warnings>
    <m:warningcount>` + strconv.Itoa(warningCount) + `</m:warningcount>
    <m:warninglist>` + warningList.String() + `</m:warninglist>
  </m:warnings>
</m:feedvalidationresponse>
</env:Body>
</env:Envelope>`
}

func startW3CStub(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	t.Setenv(w3cFeedValidatorURLEnv, server.URL)
	return server
}

func TestW3CFeedValidatorURLDefaultAndOverride(t *testing.T) {
	t.Setenv(w3cFeedValidatorURLEnv, "")
	if got := W3CFeedValidatorURL(); got != defaultW3CFeedValidatorURL {
		t.Errorf("default URL = %q, want %q", got, defaultW3CFeedValidatorURL)
	}
	t.Setenv(w3cFeedValidatorURLEnv, "http://127.0.0.1:9/check.cgi")
	if got := W3CFeedValidatorURL(); got != "http://127.0.0.1:9/check.cgi" {
		t.Errorf("override URL = %q, want local stub", got)
	}
}

func TestCheckW3CFeedValidSOAP(t *testing.T) {
	var gotOutput, gotManual, gotRawdata, gotMethod, gotType string
	startW3CStub(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotType = r.Header.Get("Content-Type")
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		gotOutput = r.Form.Get("output")
		gotManual = r.Form.Get("manual")
		gotRawdata = r.Form.Get("rawdata")
		w.Header().Set("Content-Type", "application/soap+xml")
		_, _ = io.WriteString(w, soapResponse("true", 0, 0, nil, nil))
	})

	result := CheckW3CFeed([]byte(validRSSFeed()))
	if result.Unreachable {
		t.Fatalf("valid SOAP treated as unreachable: %s", result.UnreachableReason)
	}
	if !result.Valid {
		t.Fatalf("valid SOAP reported invalid: %+v", result)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("method = %q, want POST", gotMethod)
	}
	if gotType != "application/x-www-form-urlencoded" {
		t.Errorf("content type = %q, want form encoding", gotType)
	}
	if gotOutput != "soap12" || gotManual != "1" {
		t.Errorf("form output=%q manual=%q, want soap12 and 1", gotOutput, gotManual)
	}
	if gotRawdata != validRSSFeed() {
		t.Errorf("rawdata did not match the posted feed")
	}
}

func TestCheckW3CFeedErrorsAndWarnings(t *testing.T) {
	startW3CStub(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, soapResponse(
			"false",
			1,
			1,
			[]string{"Missing channel element: description"},
			[]string{"Self reference doesn't match document location"},
		))
	})

	result := CheckW3CFeed([]byte(validRSSFeed()))
	if result.Unreachable {
		t.Fatalf("error SOAP treated as unreachable: %s", result.UnreachableReason)
	}
	if result.Valid {
		t.Fatal("error SOAP reported valid")
	}
	if result.ErrorCount != 1 || len(result.Errors) != 1 {
		t.Errorf("errors = %+v, want one W3C error", result)
	}
	if result.WarningCount != 1 || len(result.Warnings) != 1 {
		t.Errorf("warnings = %+v, want one W3C warning", result)
	}
}

func TestCheckW3CFeedWarningsStayValid(t *testing.T) {
	startW3CStub(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, soapResponse(
			"true",
			0,
			1,
			nil,
			[]string{"Self reference doesn't match document location"},
		))
	})

	result := CheckW3CFeed([]byte(validRSSFeed()))
	if result.Unreachable || !result.Valid {
		t.Fatalf("warning-only SOAP = %+v, want reachable and valid", result)
	}
	if len(result.Warnings) != 1 {
		t.Errorf("warnings = %v, want the W3C warning text", result.Warnings)
	}
}

func TestCheckW3CFeedHTTPErrorIsUnreachable(t *testing.T) {
	startW3CStub(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	})
	result := CheckW3CFeed([]byte(validRSSFeed()))
	if !result.Unreachable {
		t.Fatal("HTTP error should count as unreachable")
	}
	if !strings.Contains(result.UnreachableReason, "HTTP 503") {
		t.Errorf("reason = %q, want HTTP 503", result.UnreachableReason)
	}
}

func TestCheckW3CFeedOutageHTMLIsUnreachable(t *testing.T) {
	startW3CStub(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html><body><h1>System intrusion</h1></body></html>")
	})
	result := CheckW3CFeed([]byte(validRSSFeed()))
	if !result.Unreachable {
		t.Fatal("outage HTML should count as unreachable")
	}
}

func TestCheckW3CFeedTimeoutIsUnreachable(t *testing.T) {
	original := w3cFeedHTTPClient
	w3cFeedHTTPClient = &http.Client{Timeout: 50 * time.Millisecond}
	t.Cleanup(func() {
		w3cFeedHTTPClient = original
	})
	startW3CStub(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = io.WriteString(w, soapResponse("true", 0, 0, nil, nil))
	})
	result := CheckW3CFeed([]byte(validRSSFeed()))
	if !result.Unreachable {
		t.Fatal("timeout should count as unreachable")
	}
}

func TestCheckW3CFeedConnectionFailureIsUnreachable(t *testing.T) {
	t.Setenv(w3cFeedValidatorURLEnv, "http://127.0.0.1:1/")
	result := CheckW3CFeed([]byte(validRSSFeed()))
	if !result.Unreachable {
		t.Fatal("connection failure should count as unreachable")
	}
}

func TestCheckW3CFeedInvalidWarningCountIsUnreachable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := strings.Replace(
			soapResponse("true", 0, 0, nil, nil),
			"<m:warningcount>0</m:warningcount>",
			"<m:warningcount>nope</m:warningcount>",
			1,
		)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	t.Setenv(w3cFeedValidatorURLEnv, server.URL)
	result := CheckW3CFeed([]byte(validRSSFeed()))
	if !result.Unreachable {
		t.Fatal("SOAP with a non-integer warningcount should count as unreachable")
	}
}

func TestCheckW3CFeedValidityFalseWithoutErrorText(t *testing.T) {
	startW3CStub(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, soapResponse("false", 0, 0, nil, nil))
	})
	result := CheckW3CFeed([]byte(validRSSFeed()))
	if result.Unreachable || result.Valid {
		t.Fatalf("validity=false should be a reachable W3C failure: %+v", result)
	}
	if len(result.Errors) == 0 {
		t.Fatal("expected a synthetic W3C error when validity is false")
	}
}

func TestCheckW3CFeedInvalidSOAPCountsAreUnreachable(t *testing.T) {
	t.Setenv(w3cFeedValidatorURLEnv, startBrokenCountServer(t))
	result := CheckW3CFeed([]byte(validRSSFeed()))
	if !result.Unreachable {
		t.Fatal("SOAP with a non-integer errorcount should count as unreachable")
	}
}

func startBrokenCountServer(t *testing.T) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := strings.Replace(soapResponse("true", 0, 0, nil, nil), "<m:errorcount>0</m:errorcount>", "<m:errorcount>nope</m:errorcount>", 1)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func TestValidateFeedFileSkipsW3COnLocalError(t *testing.T) {
	called := false
	startW3CStub(t, func(w http.ResponseWriter, r *http.Request) {
		called = true
		_, _ = io.WriteString(w, soapResponse("true", 0, 0, nil, nil))
	})
	path := writeFeedFile(t, "<rss>")
	result := ValidateFeedFile(path)
	if !result.Failed() {
		t.Fatal("invalid XML should fail validation")
	}
	if called {
		t.Fatal("local errors should skip the W3C request")
	}
}

func TestValidateFeedFilePassesWithValidW3C(t *testing.T) {
	startW3CStub(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, soapResponse("true", 0, 1, nil, []string{"check the atom link"}))
	})
	path := writeFeedFile(t, validRSSFeed())
	result := ValidateFeedFile(path)
	if result.Failed() {
		t.Fatalf("valid feed failed: %+v", result)
	}
	if len(result.W3CWarnings) != 1 {
		t.Errorf("warnings = %v, want the stub warning", result.W3CWarnings)
	}
}

func TestValidateFeedFileFailsOnW3CErrors(t *testing.T) {
	startW3CStub(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, soapResponse("false", 1, 0, []string{"Missing description"}, nil))
	})
	path := writeFeedFile(t, validRSSFeed())
	result := ValidateFeedFile(path)
	if !result.Failed() {
		t.Fatal("W3C errors should fail a locally valid feed")
	}
}

func TestValidateFeedFileFallsBackWhenW3CUnreachable(t *testing.T) {
	startW3CStub(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html><body>System intrusion</body></html>")
	})
	path := writeFeedFile(t, validRSSFeed())
	result := ValidateFeedFile(path)
	if result.Failed() {
		t.Fatalf("local pass should continue when W3C is unreachable: %+v", result)
	}
	if !result.W3CUnreachable {
		t.Fatal("expected W3C unreachable fallback")
	}
}

func TestValidateFeedFileMissingFile(t *testing.T) {
	result := ValidateFeedFile(filepath.Join(t.TempDir(), "missing.xml"))
	if !result.Failed() {
		t.Fatal("missing feed file should fail validation")
	}
}
