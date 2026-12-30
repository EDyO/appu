package appu

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func MockDownload() func(string, string) error {
	return func(string, string) error {
		return nil
	}
}

func TestConfig(t *testing.T) {
	FakeDate, err := time.Parse("2006-01-02T15:04:05.999999999Z07:00", "2021-09-10T17:21:37.771516069+02:00")
	if err != nil {
		t.Errorf("Error parsing fake date: %v", err)
	}
	DownloadFile = MockDownload()

	tcs := []struct {
		Config             *Config
		expectedConfigFile string
	}{
		{
			&Config{
				Album:  "My Podcast",
				Artist: "Me",
				Bucket: "mypodcast-episodes",
				Cover:  "https://my.podcast.com/media/cover.png",
				Image:  "https://my.podcast.com/images/image.png",
				Intro:  "https://my.podcast.com/media/intro.mp3",
				Links: []string{
					"One mentioned link - https://my.podcast.com/referrals",
				},
				Master:  "https://my.podcast.com/masters/mypodcast-1.master.mp3",
				PubDate: FakeDate,
				Summary: "In this episode I'll talk about my podcast.",
				Title:   "Podcast 1 - My Podcast",
				TrackNo: 1,
			},
			"../../test_data/fixture.cfg",
		},
	}

	for _, tc := range tcs {
		expectedConfig, err := os.ReadFile(tc.expectedConfigFile)
		if err != nil {
			t.Errorf("Unexpected error loading fixture config: %v", err)
		}
		expectedConfigContents := string(expectedConfig)

		err = tc.Config.PrepareFiles()
		if err != nil {
			t.Errorf("Unexpected error: %v", err)
		}

		configFile, err := os.ReadFile("config.cfg")
		if err != nil {
			t.Errorf("Unexpected error reading config file: %v", err)
		}

		configFileContents := string(configFile)
		if configFileContents != expectedConfigContents {
			t.Errorf("Expected configuration contents are not matching: \ngot \n'%v'expected \n'%v'", configFileContents, expectedConfigContents)
		}
	}
}

func TestLoadConfigYAML(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "episode.yaml")
	configYAML := []byte("title: Podcast 1 - My Podcast\ntrackNo: 1\n")
	if err := os.WriteFile(configPath, configYAML, 0o644); err != nil {
		t.Errorf("Unexpected error writing config YAML: %v", err)
	}

	cfg, err := LoadConfigYAML(configPath)
	if err != nil {
		t.Errorf("Unexpected error loading config YAML: %v", err)
		return
	}
	if cfg.Title != "Podcast 1 - My Podcast" {
		t.Errorf("wrong title '%s', expected 'Podcast 1 - My Podcast'", cfg.Title)
	}
	if cfg.TrackNo != 1 {
		t.Errorf("wrong trackNo '%d', expected '1'", cfg.TrackNo)
	}
}

func TestLoadConfigYAMLMissingFile(t *testing.T) {
	_, err := LoadConfigYAML(filepath.Join(t.TempDir(), "missing.yaml"))
	if err == nil {
		t.Fatal("expected LoadConfigYAML to fail for a missing file")
	}
}

func TestLoadConfigYAMLInvalidYAML(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "episode.yaml")
	if err := os.WriteFile(configPath, []byte("title: [unterminated\n"), 0o644); err != nil {
		t.Fatalf("write invalid YAML: %v", err)
	}

	_, err := LoadConfigYAML(configPath)
	if err == nil {
		t.Fatal("expected LoadConfigYAML to fail for invalid YAML")
	}
}

func TestPrepareFilesPublishesMP3NameForMP4Master(t *testing.T) {
	originalDownloadFile := DownloadFile
	DownloadFile = MockDownload()
	t.Cleanup(func() {
		DownloadFile = originalDownloadFile
	})

	workDir := t.TempDir()
	t.Chdir(workDir)
	if err := os.MkdirAll(filepath.Join("data", "cfg"), 0o755); err != nil {
		t.Fatalf("create cfg directory: %v", err)
	}
	if err := os.MkdirAll(filepath.Join("data", "files"), 0o755); err != nil {
		t.Fatalf("create files directory: %v", err)
	}

	cfg := &Config{
		Album:   "My Podcast",
		Artist:  "Me",
		Bucket:  "mypodcast-episodes",
		Cover:   "https://my.podcast.com/media/cover.png",
		Intro:   "https://my.podcast.com/media/intro.mp3",
		Master:  "https://my.podcast.com/masters/mypodcast-1.master.mp4",
		PubDate: time.Date(2021, 9, 10, 17, 21, 37, 0, time.UTC),
		Summary: "In this episode I'll talk about my podcast.",
		Title:   "Podcast 1 - My Podcast",
		TrackNo: 1,
	}
	if err := cfg.PrepareFiles(); err != nil {
		t.Fatalf("PrepareFiles: %v", err)
	}

	configFile, err := os.ReadFile(filepath.Join("data", "cfg", "config.cfg"))
	if err != nil {
		t.Fatalf("read generated config: %v", err)
	}
	configText := string(configFile)
	if !strings.Contains(configText, "podcast_file   = https://my.podcast.com/masters/mypodcast-1.master.mp4") {
		t.Errorf("config.cfg should keep the MP4 master URL:\n%s", configText)
	}
	if !strings.Contains(configText, "final_file     = podcast/mypodcast-1.mp3") {
		t.Errorf("config.cfg should publish an MP3 final file:\n%s", configText)
	}
}

func TestPublishedEpisodeName(t *testing.T) {
	cases := []struct {
		trackName string
		want      string
	}{
		{"mypodcast-1.master.mp3", "mypodcast-1.mp3"},
		{"mypodcast-1.master.mp4", "mypodcast-1.mp3"},
		{"mypodcast-1.master.m4a", "mypodcast-1.mp3"},
		{"mypodcast-1.master.MP4", "mypodcast-1.mp3"},
	}
	for _, tc := range cases {
		if got := publishedEpisodeName(tc.trackName); got != tc.want {
			t.Errorf("publishedEpisodeName(%q) = %q, want %q", tc.trackName, got, tc.want)
		}
	}
}

func TestPrepareFilesDownloadFailure(t *testing.T) {
	originalDownloadFile := DownloadFile
	DownloadFile = func(string, string) error {
		return os.ErrPermission
	}
	t.Cleanup(func() {
		DownloadFile = originalDownloadFile
	})

	cfg := &Config{
		Cover: "https://my.podcast.com/media/cover.png",
	}
	err := cfg.PrepareFiles()
	if err == nil {
		t.Fatal("expected PrepareFiles to fail when the cover download fails")
	}
	if !strings.Contains(err.Error(), "error downloading cover file") {
		t.Errorf("PrepareFiles error = %q, want cover download failure", err)
	}
}
