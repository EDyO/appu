package appu

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func failIfDownloadCalled(t *testing.T) {
	t.Helper()
	GetScript = func(string) (string, error) {
		t.Fatal("GetScript should not be called when podcast YAML loading fails")
		return "", nil
	}
	GetFeed = func(string) (string, error) {
		t.Fatal("GetFeed should not be called when podcast YAML loading fails")
		return "", nil
	}
}

func TestNewPodcastMissingFile(t *testing.T) {
	restoreEpidatorHooks(t)
	failIfDownloadCalled(t)

	_, err := NewPodcast(
		"mypodcast-1.master.mp3",
		filepath.Join(t.TempDir(), "missing.yaml"),
	)
	if err == nil {
		t.Fatal("expected NewPodcast to fail for a missing file")
	}
}

func TestNewPodcastInvalidYAML(t *testing.T) {
	restoreEpidatorHooks(t)
	failIfDownloadCalled(t)

	yamlPath := writePodcastYAML(t, "feedURL: [unterminated\n")
	_, err := NewPodcast("mypodcast-1.master.mp3", yamlPath)
	if err == nil {
		t.Fatal("expected NewPodcast to fail for invalid YAML")
	}
}

func TestNewPodcastLoadsYAMLAndExtractsProperties(t *testing.T) {
	restoreEpidatorHooks(t)

	script := `<html><body>
			<p><span style="font-size:24pt;">Podcast 1 - My Podcast</span></p>
			<p><span><img src="https://my.podcast.com/images/image.png"/></span></p>
			<p style="color:#666666;">In this episode I'll talk about my podcast.</p>
			<ul>
			  <li>One mentioned link - https://my.podcast.com/referrals</li>
			</ul>
			</html></body>`
	GetScript = MockGetScript("Podcast 1", script)
	GetFeed = MockGetFeed("<rss></rss>")
	GetPubDate = MockNow(time.Date(2026, 12, 21, 8, 0, 0, 0, time.UTC))

	podcast, err := NewPodcast("mypodcast-1.master.mp3", "../../podcast.yaml.sample")
	if err != nil {
		t.Fatalf("NewPodcast: %v", err)
	}
	if podcast.FeedURL != "http://my.podcast.com/podcast/feed.xml" {
		t.Errorf("FeedURL = %q, want the podcast YAML value", podcast.FeedURL)
	}
	if podcast.trackName != "mypodcast-1.master.mp3" {
		t.Errorf("trackName = %q, want the requested track name", podcast.trackName)
	}
	if podcast.details == nil {
		t.Fatal("details map was not initialized")
	}
	if podcast.details["title"] != "Podcast 1 - My Podcast" {
		t.Errorf("title = %q, want the extracted script title", podcast.details["title"])
	}
	if podcast.details["master"] != "https://my.podcast.com/masters/mypodcast-1.master.mp3" {
		t.Errorf("master = %q, want the track name substituted into masterURLPattern", podcast.details["master"])
	}
	if podcast.details["trackNo"] != 1 {
		t.Errorf("trackNo = %v, want 1", podcast.details["trackNo"])
	}
}

func TestNewPodcastScriptDownloadError(t *testing.T) {
	restoreEpidatorHooks(t)
	GetScript = func(string) (string, error) {
		return "", errors.New("script download failed")
	}
	GetFeed = MockGetFeed("<rss></rss>")

	_, err := NewPodcast("mypodcast-1.master.mp3", "../../podcast.yaml.sample")
	if err == nil {
		t.Fatal("expected NewPodcast to fail when the script download fails")
	}
	if !strings.Contains(err.Error(), "script download failed") {
		t.Errorf("error = %q, want script download failure", err)
	}
}

func TestGetFeedReadsHTTPBody(t *testing.T) {
	restoreEpidatorHooks(t)
	GetFeed = originalGetFeed

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		_, _ = w.Write([]byte("<rss>feed</rss>"))
	}))
	t.Cleanup(server.Close)

	got, err := GetFeed(server.URL)
	if err != nil {
		t.Fatalf("GetFeed: %v", err)
	}
	if got != "<rss>feed</rss>" {
		t.Errorf("GetFeed body = %q, want the HTTP response body", got)
	}
}

func TestGetFeedInvalidURL(t *testing.T) {
	restoreEpidatorHooks(t)
	GetFeed = originalGetFeed

	_, err := GetFeed("http://127.0.0.1:1/missing-feed.xml")
	if err == nil {
		t.Fatal("expected GetFeed to fail for an unreachable URL")
	}
}

func TestNewPodcastFeedDownloadError(t *testing.T) {
	restoreEpidatorHooks(t)
	GetScript = MockGetScript("Podcast 1", `<html><body>
			<p><span style="font-size:24pt;">Podcast 1 - My Podcast</span></p>
			<p style="color:#666666;">In this episode I'll talk about my podcast.</p>
			</body></html>`)
	GetFeed = func(string) (string, error) {
		return "", errors.New("feed download failed")
	}

	_, err := NewPodcast("mypodcast-1.master.mp3", "../../podcast.yaml.sample")
	if err == nil {
		t.Fatal("expected NewPodcast to fail when the feed download fails")
	}
	if !strings.Contains(err.Error(), "feed download failed") {
		t.Errorf("error = %q, want feed download failure", err)
	}
}
