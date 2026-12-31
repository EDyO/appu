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

func writePodcastYAML(t *testing.T, path, feedURL string) {
	t.Helper()
	contents := fmt.Sprintf("feedURL: %s\n", feedURL)
	if strings.TrimSpace(feedURL) == "" {
		contents = fmt.Sprintf("feedURL: %q\n", feedURL)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write podcast YAML: %v", err)
	}
}

func setPodcastYAML(t *testing.T, path string) {
	t.Helper()
	t.Setenv("PODCAST_YAML", path)
}

func TestFeedupdaterMissingArguments(t *testing.T) {
	err := run([]string{"feedupdater"})
	if err == nil {
		t.Fatal("expected feedupdater to return a usage error when the episode YAML argument is missing")
	}
	if !strings.Contains(err.Error(), "usage: feedupdater <episode YAML>") {
		t.Errorf("error = %q, want usage error", err)
	}
}

func TestFeedupdaterExtraArguments(t *testing.T) {
	err := run([]string{
		"feedupdater",
		"episode.yaml",
		"https://podcast.example.com/feed.xml",
	})
	if err == nil {
		t.Fatal("expected feedupdater to fail when extra positional arguments are present")
	}
	if !strings.Contains(err.Error(), "usage: feedupdater <episode YAML>") {
		t.Errorf("error = %q, want usage error", err)
	}
}

func TestFeedupdaterMissingPodcastYAML(t *testing.T) {
	t.Chdir(t.TempDir())
	setPodcastYAML(t, filepath.Join(t.TempDir(), "missing.yaml"))

	err := run([]string{"feedupdater", "episode.yaml"})
	if err == nil {
		t.Fatal("expected feedupdater to fail when the podcast YAML cannot be read")
	}
	if !strings.Contains(err.Error(), "Error loading podcast YAML") {
		t.Errorf("error = %q, want podcast YAML load failure", err)
	}
}

func TestFeedupdaterEmptyFeedURL(t *testing.T) {
	workDir := t.TempDir()
	t.Chdir(workDir)
	podcastYAML := filepath.Join(workDir, "podcast.yaml")
	writePodcastYAML(t, podcastYAML, "")
	setPodcastYAML(t, podcastYAML)

	err := run([]string{"feedupdater", "episode.yaml"})
	if err == nil {
		t.Fatal("expected feedupdater to fail when feedURL is empty")
	}
	if !strings.Contains(err.Error(), "missing feedURL") {
		t.Errorf("error = %q, want empty feedURL failure", err)
	}
}

func TestFeedupdaterWhitespaceFeedURL(t *testing.T) {
	workDir := t.TempDir()
	t.Chdir(workDir)
	podcastYAML := filepath.Join(workDir, "podcast.yaml")
	writePodcastYAML(t, podcastYAML, "   ")
	setPodcastYAML(t, podcastYAML)

	err := run([]string{"feedupdater", "episode.yaml"})
	if err == nil {
		t.Fatal("expected feedupdater to fail when feedURL is whitespace-only")
	}
	if !strings.Contains(err.Error(), "missing feedURL") {
		t.Errorf("error = %q, want missing feedURL failure", err)
	}
}

func TestFeedupdaterInvalidPodcastYAML(t *testing.T) {
	workDir := t.TempDir()
	t.Chdir(workDir)
	podcastYAML := filepath.Join(workDir, "podcast.yaml")
	if err := os.WriteFile(podcastYAML, []byte("feedURL: [unterminated\n"), 0o644); err != nil {
		t.Fatalf("write invalid podcast YAML: %v", err)
	}
	setPodcastYAML(t, podcastYAML)

	err := run([]string{"feedupdater", "episode.yaml"})
	if err == nil {
		t.Fatal("expected feedupdater to fail when the podcast YAML is invalid")
	}
	if !strings.Contains(err.Error(), "Error loading podcast YAML") {
		t.Errorf("error = %q, want invalid podcast YAML failure", err)
	}
}

func TestFeedupdaterConfigLoadFailure(t *testing.T) {
	workDir := t.TempDir()
	t.Chdir(workDir)
	podcastYAML := filepath.Join(workDir, "podcast.yaml")
	writePodcastYAML(t, podcastYAML, "https://podcast.example.com/feed.xml")
	setPodcastYAML(t, podcastYAML)

	err := run([]string{
		"feedupdater",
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
	workDir := t.TempDir()
	t.Chdir(workDir)

	podcastYAML := filepath.Join(workDir, "podcast.yaml")
	writePodcastYAML(t, podcastYAML, "https://podcast.example.com/feed.xml")
	setPodcastYAML(t, podcastYAML)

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
	runErr := run([]string{"feedupdater", "episode.yaml"})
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

func TestFeedupdaterDefaultPodcastYAML(t *testing.T) {
	workDir := t.TempDir()
	t.Chdir(workDir)
	t.Setenv("PODCAST_YAML", "")

	writePodcastYAML(t, "podcast.yaml", "https://podcast.example.com/feed.xml")

	err := run([]string{
		"feedupdater",
		filepath.Join(workDir, "missing.yaml"),
	})
	if err == nil {
		t.Fatal("expected feedupdater to reach episode YAML loading after defaulting to podcast.yaml")
	}
	if !strings.Contains(err.Error(), "Error loading config file:") {
		t.Errorf("error = %q, want default podcast.yaml to load before the missing episode YAML", err)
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

func feedupdaterEnv(podcastYAML string) []string {
	env := make([]string, 0, len(os.Environ())+1)
	for _, item := range os.Environ() {
		if strings.HasPrefix(item, "PODCAST_YAML=") {
			continue
		}
		env = append(env, item)
	}
	if podcastYAML != "" {
		env = append(env, "PODCAST_YAML="+podcastYAML)
	}
	return env
}

func runFeedupdaterBinary(t *testing.T, bin, workDir, yamlPath, stdoutPath, podcastYAML string, extraArgs ...string) (string, error) {
	t.Helper()

	args := []string{yamlPath}
	args = append(args, extraArgs...)
	cmd := exec.Command(bin, args...)
	cmd.Dir = workDir
	cmd.Env = feedupdaterEnv(podcastYAML)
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
	podcastYAML := filepath.Join(workDir, "custom-podcast.yaml")
	writePodcastYAML(t, podcastYAML, local.feedURL())
	stdoutPath := filepath.Join(workDir, "new_feed.xml")

	output, err := runFeedupdaterBinary(
		t,
		bin,
		workDir,
		yamlPath,
		stdoutPath,
		podcastYAML,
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

func TestFeedupdaterBinaryDefaultPodcastYAML(t *testing.T) {
	bin := buildFeedupdaterBinary(t)
	local := startLocalFeedServer(t)
	workDir := t.TempDir()
	yamlPath := writeLocalEpisodeYAML(t, workDir, local.episodeURL())
	writePodcastYAML(t, filepath.Join(workDir, "podcast.yaml"), local.feedURL())
	stdoutPath := filepath.Join(workDir, "new_feed.xml")

	output, err := runFeedupdaterBinary(
		t,
		bin,
		workDir,
		yamlPath,
		stdoutPath,
		"",
	)
	if err != nil {
		t.Fatalf("feedupdater with default podcast.yaml: %v\n%s", err, output)
	}

	newFeed, err := os.ReadFile(stdoutPath)
	if err != nil {
		t.Fatalf("read redirected stdout new_feed.xml: %v", err)
	}
	assertUpdatedLocalFeed(t, string(newFeed), local.episodeURL(), len(local.episodeBytes))
}

func TestFeedupdaterBinaryDownloadFailure(t *testing.T) {
	bin := buildFeedupdaterBinary(t)
	workDir := t.TempDir()
	yamlPath := writeLocalEpisodeYAML(t, workDir, "http://127.0.0.1:1/episodes/mypodcast-1.mp3")
	podcastYAML := filepath.Join(workDir, "podcast.yaml")
	writePodcastYAML(t, podcastYAML, "http://127.0.0.1:1/podcast/feed.xml")
	stdoutPath := filepath.Join(workDir, "new_feed.xml")

	output, err := runFeedupdaterBinary(
		t,
		bin,
		workDir,
		yamlPath,
		stdoutPath,
		podcastYAML,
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
	podcastYAML := filepath.Join(workDir, "podcast.yaml")
	writePodcastYAML(t, podcastYAML, local.feedURL())
	missingYAML := filepath.Join(workDir, "missing.yaml")
	stdoutPath := filepath.Join(workDir, "new_feed.xml")

	output, err := runFeedupdaterBinary(
		t,
		bin,
		workDir,
		missingYAML,
		stdoutPath,
		podcastYAML,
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

func TestFeedupdaterBinaryMissingEpisodeArgument(t *testing.T) {
	bin := buildFeedupdaterBinary(t)
	workDir := t.TempDir()

	cmd := exec.Command(bin)
	cmd.Dir = workDir
	output, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected feedupdater to fail when the episode YAML argument is missing\n%s", output)
	}
	if !strings.Contains(string(output), "usage: feedupdater <episode YAML>") {
		t.Errorf("output = %q, want usage error", output)
	}
}

func TestFeedupdaterBinaryExtraArguments(t *testing.T) {
	bin := buildFeedupdaterBinary(t)
	local := startLocalFeedServer(t)
	workDir := t.TempDir()
	yamlPath := writeLocalEpisodeYAML(t, workDir, local.episodeURL())
	podcastYAML := filepath.Join(workDir, "podcast.yaml")
	writePodcastYAML(t, podcastYAML, local.feedURL())

	output, err := runFeedupdaterBinary(
		t,
		bin,
		workDir,
		yamlPath,
		"",
		podcastYAML,
		local.feedURL(),
	)
	if err == nil {
		t.Fatalf("expected feedupdater to fail when extra positional arguments are present\n%s", output)
	}
	if !strings.Contains(output, "usage: feedupdater <episode YAML>") {
		t.Errorf("output = %q, want usage error", output)
	}
}

func TestFeedupdaterBinaryMissingPodcastYAML(t *testing.T) {
	bin := buildFeedupdaterBinary(t)
	workDir := t.TempDir()
	yamlPath := writeLocalEpisodeYAML(t, workDir, "https://podcast.example.com/episodes/mypodcast-1.mp3")
	missingPodcastYAML := filepath.Join(workDir, "missing-podcast.yaml")

	output, err := runFeedupdaterBinary(
		t,
		bin,
		workDir,
		yamlPath,
		"",
		missingPodcastYAML,
	)
	if err == nil {
		t.Fatalf("expected feedupdater to fail when the podcast YAML is missing\n%s", output)
	}
	if !strings.Contains(output, "Error loading podcast YAML") {
		t.Errorf("output = %q, want missing podcast YAML failure", output)
	}
}

func TestFeedupdaterBinaryEmptyFeedURL(t *testing.T) {
	bin := buildFeedupdaterBinary(t)
	workDir := t.TempDir()
	yamlPath := writeLocalEpisodeYAML(t, workDir, "https://podcast.example.com/episodes/mypodcast-1.mp3")
	podcastYAML := filepath.Join(workDir, "podcast.yaml")
	writePodcastYAML(t, podcastYAML, "")

	output, err := runFeedupdaterBinary(
		t,
		bin,
		workDir,
		yamlPath,
		"",
		podcastYAML,
	)
	if err == nil {
		t.Fatalf("expected feedupdater to fail when feedURL is empty\n%s", output)
	}
	if !strings.Contains(output, "missing feedURL") {
		t.Errorf("output = %q, want empty feedURL failure", output)
	}
}

func TestFeedupdaterBinaryWhitespaceFeedURL(t *testing.T) {
	bin := buildFeedupdaterBinary(t)
	workDir := t.TempDir()
	yamlPath := writeLocalEpisodeYAML(t, workDir, "https://podcast.example.com/episodes/mypodcast-1.mp3")
	podcastYAML := filepath.Join(workDir, "podcast.yaml")
	writePodcastYAML(t, podcastYAML, " \t ")

	output, err := runFeedupdaterBinary(
		t,
		bin,
		workDir,
		yamlPath,
		"",
		podcastYAML,
	)
	if err == nil {
		t.Fatalf("expected feedupdater to fail when feedURL is whitespace-only\n%s", output)
	}
	if !strings.Contains(output, "missing feedURL") {
		t.Errorf("output = %q, want missing feedURL failure", output)
	}
}
