package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

var (
	feedupdaterBinaryOnce sync.Once
	feedupdaterBinaryPath string
	feedupdaterBinaryErr  error
	feedupdaterBinaryLog  string
)

func buildFeedupdaterBinary(t *testing.T) string {
	t.Helper()
	feedupdaterBinaryOnce.Do(func() {
		dir, err := os.MkdirTemp("", "feedupdater-bin-")
		if err != nil {
			feedupdaterBinaryErr = err
			return
		}
		feedupdaterBinaryPath = filepath.Join(dir, "feedupdater")
		cmd := exec.Command("go", "build", "-o", feedupdaterBinaryPath, ".")
		output, err := cmd.CombinedOutput()
		feedupdaterBinaryLog = string(output)
		feedupdaterBinaryErr = err
	})
	if feedupdaterBinaryErr != nil {
		t.Fatalf("go build feedupdater: %v\n%s", feedupdaterBinaryErr, feedupdaterBinaryLog)
	}
	return feedupdaterBinaryPath
}

type localFeedServer struct {
	server       *httptest.Server
	feedXML      []byte
	episodeBytes []byte
}

func startLocalFeedServer(t *testing.T) *localFeedServer {
	t.Helper()

	feedXML, err := os.ReadFile(filepath.Join(repoRoot(t), "test_data", "local-feed.xml"))
	if err != nil {
		t.Fatalf("read local feed fixture: %v", err)
	}
	episodeBytes := []byte("local-episode-audio-fixture")

	mux := http.NewServeMux()
	mux.HandleFunc("/podcast/feed.xml", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("feed method = %s, want GET", r.Method)
		}
		_, _ = w.Write(feedXML)
	})
	mux.HandleFunc("/episodes/mypodcast-1.mp3", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead && r.Method != http.MethodGet {
			t.Errorf("episode method = %s, want HEAD or GET", r.Method)
		}
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(episodeBytes)))
		if r.Method == http.MethodGet {
			_, _ = w.Write(episodeBytes)
		}
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &localFeedServer{
		server:       server,
		feedXML:      feedXML,
		episodeBytes: episodeBytes,
	}
}

func (s *localFeedServer) feedURL() string {
	return s.server.URL + "/podcast/feed.xml"
}

func (s *localFeedServer) episodeURL() string {
	return s.server.URL + "/episodes/mypodcast-1.mp3"
}

func writeLocalEpisodeYAML(t *testing.T, workDir, episodeURL string) string {
	t.Helper()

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
	path := filepath.Join(workDir, "mypodcast-1.yaml")
	if err := os.WriteFile(path, configYAML, 0o644); err != nil {
		t.Fatalf("write episode YAML: %v", err)
	}
	return path
}

func runFeedupdaterBinary(t *testing.T, bin, workDir, feedURL, yamlPath, stdoutPath string) (string, error) {
	t.Helper()

	cmd := exec.Command(bin, feedURL, yamlPath)
	cmd.Dir = workDir
	stderr, err := os.Create(filepath.Join(workDir, "feedupdater.stderr"))
	if err != nil {
		t.Fatalf("create stderr capture: %v", err)
	}
	cmd.Stderr = stderr

	if stdoutPath != "" {
		stdout, err := os.Create(stdoutPath)
		if err != nil {
			stderr.Close()
			t.Fatalf("create stdout redirect: %v", err)
		}
		cmd.Stdout = stdout
		runErr := cmd.Run()
		stdout.Close()
		stderr.Close()
		return readCommandOutput(t, workDir, stdoutPath, runErr)
	}

	runErr := cmd.Run()
	stderr.Close()
	return readCommandOutput(t, workDir, "", runErr)
}

func readCommandOutput(t *testing.T, workDir, stdoutPath string, runErr error) (string, error) {
	t.Helper()

	stderrBytes, err := os.ReadFile(filepath.Join(workDir, "feedupdater.stderr"))
	if err != nil {
		t.Fatalf("read feedupdater stderr: %v", err)
	}
	output := string(stderrBytes)
	if stdoutPath != "" {
		stdoutBytes, err := os.ReadFile(stdoutPath)
		if err != nil {
			t.Fatalf("read redirected stdout: %v", err)
		}
		output = string(stdoutBytes) + output
	}
	return output, runErr
}

func assertUpdatedLocalFeed(t *testing.T, xmlOutput, episodeURL string, episodeLength int) {
	t.Helper()

	if !strings.Contains(xmlOutput, "EDyO 109 - New episode") {
		t.Errorf("updated feed does not contain the new episode title:\n%s", xmlOutput)
	}
	if !strings.Contains(xmlOutput, episodeURL) {
		t.Errorf("updated feed does not contain the local episode URL %q:\n%s", episodeURL, xmlOutput)
	}
	if !strings.Contains(xmlOutput, "Earlier episode") {
		t.Errorf("updated feed dropped the earlier episode:\n%s", xmlOutput)
	}
	wantLength := fmt.Sprintf(`length="%d"`, episodeLength)
	if !strings.Contains(xmlOutput, wantLength) {
		t.Errorf("updated feed does not contain local Content-Length %s:\n%s", wantLength, xmlOutput)
	}
}

func TestFeedupdaterBinaryLocalFeed(t *testing.T) {
	bin := buildFeedupdaterBinary(t)
	local := startLocalFeedServer(t)
	workDir := t.TempDir()
	yamlPath := writeLocalEpisodeYAML(t, workDir, local.episodeURL())
	stdoutPath := filepath.Join(workDir, "new_feed.xml")

	output, err := runFeedupdaterBinary(
		t,
		bin,
		workDir,
		local.feedURL(),
		yamlPath,
		stdoutPath,
	)
	if err != nil {
		t.Fatalf("documented feedupdater command: %v\n%s", err, output)
	}

	newFeed, err := os.ReadFile(stdoutPath)
	if err != nil {
		t.Fatalf("read redirected stdout new_feed.xml: %v", err)
	}
	assertUpdatedLocalFeed(t, string(newFeed), local.episodeURL(), len(local.episodeBytes))

	downloadedFeed, err := os.ReadFile(filepath.Join(workDir, "feed_podcast.xml"))
	if err != nil {
		t.Fatalf("expected feedupdater to write feed_podcast.xml: %v", err)
	}
	if string(downloadedFeed) != string(local.feedXML) {
		t.Errorf("feed_podcast.xml = %q, want the downloaded local feed fixture", downloadedFeed)
	}
	if strings.Contains(string(downloadedFeed), "EDyO 109 - New episode") {
		t.Errorf("feed_podcast.xml should keep the downloaded feed, not the updated episode:\n%s", downloadedFeed)
	}
}

func TestFeedupdaterBinaryDownloadFailure(t *testing.T) {
	bin := buildFeedupdaterBinary(t)
	workDir := t.TempDir()
	yamlPath := writeLocalEpisodeYAML(t, workDir, "http://127.0.0.1:1/episodes/mypodcast-1.mp3")
	stdoutPath := filepath.Join(workDir, "new_feed.xml")

	output, err := runFeedupdaterBinary(
		t,
		bin,
		workDir,
		"http://127.0.0.1:1/podcast/feed.xml",
		yamlPath,
		stdoutPath,
	)
	if err == nil {
		t.Fatalf("expected feedupdater to fail when the local feed cannot be downloaded\n%s", output)
	}
	if !strings.Contains(output, "Error downloading feed") {
		t.Errorf("output = %q, want feed download failure", output)
	}
	if _, err := os.Stat(stdoutPath); err == nil {
		newFeed, readErr := os.ReadFile(stdoutPath)
		if readErr != nil {
			t.Fatalf("read new_feed.xml after download failure: %v", readErr)
		}
		if strings.Contains(string(newFeed), "EDyO 109 - New episode") {
			t.Errorf("download failure should not write an updated feed:\n%s", newFeed)
		}
	}
}

func TestFeedupdaterBinaryMissingEpisodeYAML(t *testing.T) {
	bin := buildFeedupdaterBinary(t)
	local := startLocalFeedServer(t)
	workDir := t.TempDir()
	missingYAML := filepath.Join(workDir, "missing.yaml")
	stdoutPath := filepath.Join(workDir, "new_feed.xml")

	output, err := runFeedupdaterBinary(
		t,
		bin,
		workDir,
		local.feedURL(),
		missingYAML,
		stdoutPath,
	)
	if err == nil {
		t.Fatalf("expected feedupdater to fail when the episode YAML is missing\n%s", output)
	}
	if !strings.Contains(output, "Error loading config file:") {
		t.Errorf("output = %q, want missing episode YAML failure", output)
	}
	if _, err := os.Stat(filepath.Join(workDir, "feed_podcast.xml")); !os.IsNotExist(err) {
		t.Errorf("feed_podcast.xml should not be written when the episode YAML is missing")
	}
}
