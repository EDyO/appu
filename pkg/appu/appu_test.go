package appu

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestExtractFileNameFromURL(t *testing.T) {
	tcs := []struct {
		URL              string
		expectedFileName string
	}{
		{
			URL:              "https://cloudstorage.example.com/file.png",
			expectedFileName: "file.png",
		},
		{
			URL:              "https://cloudstorage.example.com/file.png?some-param=some-value",
			expectedFileName: "file.png",
		},
	}

	for _, tc := range tcs {
		fileName := extractFileNameFromURL(tc.URL)

		if fileName != tc.expectedFileName {
			t.Errorf("wrong file name '%s', expected '%s'", fileName, tc.expectedFileName)
		}
	}
}

func TestDownloadFileWritesHTTPBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		_, _ = w.Write([]byte("<rss>feed</rss>"))
	}))
	t.Cleanup(server.Close)

	dest := filepath.Join(t.TempDir(), "feed.xml")
	if err := DownloadFile(server.URL, dest); err != nil {
		t.Fatalf("DownloadFile: %v", err)
	}

	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read downloaded file: %v", err)
	}
	if string(got) != "<rss>feed</rss>" {
		t.Errorf("downloaded body = %q, want %q", got, "<rss>feed</rss>")
	}
}

func TestDownloadFileHTTPErrorStillWritesBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "missing feed", http.StatusNotFound)
	}))
	t.Cleanup(server.Close)

	dest := filepath.Join(t.TempDir(), "feed.xml")
	if err := DownloadFile(server.URL, dest); err != nil {
		t.Fatalf("DownloadFile: %v", err)
	}

	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read downloaded file: %v", err)
	}
	if len(got) == 0 {
		t.Fatal("expected the current downloader to write the error response body")
	}
}

func TestDownloadFileInvalidURL(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "feed.xml")
	if err := DownloadFile("http://127.0.0.1:1/missing-feed.xml", dest); err == nil {
		t.Fatal("expected DownloadFile to fail for an unreachable URL")
	}
}

func TestGetEpisodeLengthReadsContentLength(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead {
			t.Errorf("method = %s, want HEAD", r.Method)
		}
		w.Header().Set("Content-Length", "1900000")
	}))
	t.Cleanup(server.Close)

	got, err := GetEpisodeLength(server.URL + "/episode.mp3")
	if err != nil {
		t.Fatalf("GetEpisodeLength: %v", err)
	}
	if got != 1900000 {
		t.Errorf("length = %d, want 1900000", got)
	}
}

func TestGetEpisodeLengthInvalidURL(t *testing.T) {
	if _, err := GetEpisodeLength("http://127.0.0.1:1/episode.mp3"); err == nil {
		t.Fatal("expected GetEpisodeLength to fail for an unreachable URL")
	}
}
