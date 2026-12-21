package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EDyO/appu/pkg/appu"
)

func TestEpidatorMissingArguments(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected epidator to panic when the track name argument is missing")
		}
	}()

	_ = run([]string{"epidator"})
}

func TestEpidatorConfigLoadFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PODCAST_YAML", filepath.Join(t.TempDir(), "missing.yaml"))

	err := run([]string{"epidator", "mypodcast-1.master.mp3"})
	if err == nil {
		t.Fatal("expected epidator to fail when podcast YAML cannot be loaded")
	}
}

func TestEpidatorSuccessWritesEpisodeYAML(t *testing.T) {
	sample, err := os.ReadFile(filepath.Join("..", "..", "podcast.yaml.sample"))
	if err != nil {
		t.Fatalf("read podcast.yaml.sample: %v", err)
	}

	workDir := t.TempDir()
	t.Chdir(workDir)

	if err := os.WriteFile("podcast.yaml", sample, 0o644); err != nil {
		t.Fatalf("write podcast.yaml: %v", err)
	}

	originalGetScript := appu.GetScript
	originalGetFeed := appu.GetFeed
	originalDownloadFile := appu.DownloadFile
	appu.GetScript = func(string) (string, error) {
		return `<html><body>
			<p><span style="font-size:24pt;">Podcast 1 - My Podcast</span></p>
			<p><span><img src="https://my.podcast.com/images/image.png"/></span></p>
			<p style="color:#666666;">In this episode I'll talk about my podcast.</p>
			<ul>
			  <li>One mentioned link - https://my.podcast.com/referrals</li>
			</ul>
			</body></html>`, nil
	}
	appu.GetFeed = func(string) (string, error) {
		return "<rss></rss>", nil
	}
	appu.DownloadFile = func(string, string) error {
		return nil
	}
	t.Cleanup(func() {
		appu.GetScript = originalGetScript
		appu.GetFeed = originalGetFeed
		appu.DownloadFile = originalDownloadFile
	})

	if err := run([]string{"epidator", "mypodcast-1.master.mp3"}); err != nil {
		t.Fatalf("epidator success path: %v", err)
	}

	episodeYAML, err := os.ReadFile("mypodcast-1.yaml")
	if err != nil {
		t.Fatalf("read episode YAML: %v", err)
	}
	if !strings.Contains(string(episodeYAML), "Podcast 1 - My Podcast") {
		t.Errorf("episode YAML does not contain the extracted title:\n%s", episodeYAML)
	}

	configFile, err := os.ReadFile(filepath.Join("data", "cfg", "config.cfg"))
	if err != nil {
		t.Fatalf("read generated config.cfg: %v", err)
	}
	if !strings.Contains(string(configFile), "podcast_bucket = mypodcast-episodes") {
		t.Errorf("config.cfg does not contain the current bucket field:\n%s", configFile)
	}
}
