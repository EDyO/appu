package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/EDyO/appu/pkg/appu"
	"gopkg.in/yaml.v2"
)

func TestFeedupdaterMissingArguments(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected feedupdater to panic when required arguments are missing")
		}
	}()

	_ = run([]string{"feedupdater"})
}

func TestFeedupdaterConfigLoadFailure(t *testing.T) {
	t.Chdir(t.TempDir())

	err := run([]string{
		"feedupdater",
		"https://podcast.example.com/feed.xml",
		filepath.Join(t.TempDir(), "missing.yaml"),
	})
	if err == nil {
		t.Fatal("expected feedupdater to fail when the episode YAML cannot be loaded")
	}
	if !strings.Contains(err.Error(), "Error loading config file:") {
		t.Errorf("error = %q, want config load failure", err)
	}
}

func TestFeedupdaterSuccessWritesUpdatedFeed(t *testing.T) {
	t.Chdir(t.TempDir())

	episodeURL := "https://podcast.example.com/episodes/109.mp3"
	cfg := appu.Config{
		EpisodeURL: episodeURL,
		Title:      "EDyO 109 - New episode",
		Summary:    "New episode notes",
		PubDate:    time.Date(2026, 12, 17, 9, 37, 50, 0, time.UTC),
	}
	configYAML, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal episode YAML: %v", err)
	}
	if err := os.WriteFile("episode.yaml", configYAML, 0o644); err != nil {
		t.Fatalf("write episode YAML: %v", err)
	}

	feedXML := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd">
  <channel>
    <title>Example Podcast</title>
    <link>https://podcast.example.com</link>
    <description>Example feed</description>
    <itunes:owner><itunes:name>Host</itunes:name><itunes:email>host@example.com</itunes:email></itunes:owner>
    <item>
      <title>Earlier episode</title>
      <guid>https://podcast.example.com/episodes/108.mp3</guid>
      <description>Keep this one</description>
      <pubDate>Thu, 10 Dec 2026 08:35:50 +0000</pubDate>
      <enclosure url="https://podcast.example.com/episodes/108.mp3" length="10" type="audio/mpeg"/>
    </item>
  </channel>
</rss>`

	originalDownloadFile := appu.DownloadFile
	originalGetEpisodeLength := appu.GetEpisodeLength
	appu.DownloadFile = func(_, destination string) error {
		return os.WriteFile(destination, []byte(feedXML), 0o644)
	}
	appu.GetEpisodeLength = func(string) (int, error) {
		return 1900000, nil
	}
	t.Cleanup(func() {
		appu.DownloadFile = originalDownloadFile
		appu.GetEpisodeLength = originalGetEpisodeLength
	})

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	originalStdout := os.Stdout
	os.Stdout = writer
	runErr := run([]string{
		"feedupdater",
		"https://podcast.example.com/feed.xml",
		"episode.yaml",
	})
	writer.Close()
	os.Stdout = originalStdout
	if runErr != nil {
		t.Fatalf("feedupdater success path: %v", runErr)
	}

	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read feedupdater stdout: %v", err)
	}
	xmlOutput := string(output)
	if !strings.Contains(xmlOutput, cfg.Title) {
		t.Errorf("stdout does not contain the new episode title:\n%s", xmlOutput)
	}
	if !strings.Contains(xmlOutput, "Earlier episode") {
		t.Errorf("stdout dropped the existing episode:\n%s", xmlOutput)
	}
	if _, err := os.Stat("feed_podcast.xml"); err != nil {
		t.Errorf("expected feedupdater to keep writing feed_podcast.xml: %v", err)
	}
}
