package appu

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadPodcastYAMLReadsFeedURLWithoutDownloading(t *testing.T) {
	path := filepath.Join(t.TempDir(), "podcast.yaml")
	if err := os.WriteFile(path, []byte("feedURL: https://podcast.example.com/feed.xml\n"), 0o644); err != nil {
		t.Fatalf("write podcast YAML: %v", err)
	}

	podcast, err := LoadPodcastYAML(path)
	if err != nil {
		t.Fatalf("LoadPodcastYAML: %v", err)
	}
	if podcast.FeedURL != "https://podcast.example.com/feed.xml" {
		t.Errorf("FeedURL = %q, want the podcast YAML value", podcast.FeedURL)
	}
}

func TestLoadPodcastYAMLMissingFile(t *testing.T) {
	_, err := LoadPodcastYAML(filepath.Join(t.TempDir(), "missing.yaml"))
	if err == nil {
		t.Fatal("expected LoadPodcastYAML to fail for a missing file")
	}
}

func TestLoadPodcastYAMLInvalidYAML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "podcast.yaml")
	if err := os.WriteFile(path, []byte("feedURL: [unterminated\n"), 0o644); err != nil {
		t.Fatalf("write invalid podcast YAML: %v", err)
	}

	_, err := LoadPodcastYAML(path)
	if err == nil {
		t.Fatal("expected LoadPodcastYAML to fail for invalid YAML")
	}
}
