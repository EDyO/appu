package main

import (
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

func TestEpidatorUnsupportedMasterExtension(t *testing.T) {
	err := run([]string{"epidator", "mypodcast-1.master.wav"})
	if err == nil {
		t.Fatal("expected epidator to reject an unsupported master extension")
	}
	if !strings.Contains(err.Error(), "accepted extensions: .mp3, .mp4, .m4a") {
		t.Errorf("error = %q, want accepted extension list", err)
	}
}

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

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

var (
	epidatorBinaryOnce sync.Once
	epidatorBinaryPath string
	epidatorBinaryErr  error
	epidatorBinaryLog  string
)

func buildEpidatorBinary(t *testing.T) string {
	t.Helper()
	epidatorBinaryOnce.Do(func() {
		dir, err := os.MkdirTemp("", "epidator-bin-")
		if err != nil {
			epidatorBinaryErr = err
			return
		}
		epidatorBinaryPath = filepath.Join(dir, "epidator")
		cmd := exec.Command("go", "build", "-o", epidatorBinaryPath, ".")
		output, err := cmd.CombinedOutput()
		epidatorBinaryLog = string(output)
		epidatorBinaryErr = err
	})
	if epidatorBinaryErr != nil {
		t.Fatalf("go build epidator: %v\n%s", epidatorBinaryErr, epidatorBinaryLog)
	}
	return epidatorBinaryPath
}

func startLocalPodcastServer(t *testing.T) *httptest.Server {
	t.Helper()

	feed, err := os.ReadFile(filepath.Join(repoRoot(t), "test_data", "feed.xml"))
	if err != nil {
		t.Fatalf("read feed fixture: %v", err)
	}
	cover := []byte("cover-png-fixture")

	mux := http.NewServeMux()
	mux.HandleFunc("/podcast/feed.xml", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("feed method = %s, want GET", r.Method)
		}
		_, _ = w.Write(feed)
	})
	mux.HandleFunc("/media/cover.png", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("cover method = %s, want GET", r.Method)
		}
		_, _ = w.Write(cover)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func writeLocalPodcastYAML(t *testing.T, workDir, serverURL string) string {
	t.Helper()

	sample, err := os.ReadFile(filepath.Join(repoRoot(t), "podcast.yaml.sample"))
	if err != nil {
		t.Fatalf("read podcast.yaml.sample: %v", err)
	}

	contents := string(sample)
	contents = strings.Replace(
		contents,
		"http://my.podcast.com/podcast/feed.xml",
		serverURL+"/podcast/feed.xml",
		1,
	)
	contents = strings.Replace(
		contents,
		"https://my.podcast.com/media/cover.png",
		serverURL+"/media/cover.png",
		1,
	)

	path := filepath.Join(workDir, "podcast.yaml")
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write local podcast.yaml: %v", err)
	}
	return path
}

func epidatorEnv(podcastYAML, scriptHTML string) []string {
	env := []string{}
	for _, item := range os.Environ() {
		if strings.HasPrefix(item, "PODCAST_YAML=") ||
			strings.HasPrefix(item, "SCRIPT_HTML=") ||
			strings.HasPrefix(item, "DRIVE_CREDENTIALS_FILE=") {
			continue
		}
		env = append(env, item)
	}
	env = append(env, "PODCAST_YAML="+podcastYAML)
	if scriptHTML != "" {
		env = append(env, "SCRIPT_HTML="+scriptHTML)
	}
	return env
}

func runEpidatorBinary(t *testing.T, bin, workDir string, env []string) (string, error) {
	t.Helper()
	return runEpidatorBinaryTrack(t, bin, workDir, env, "mypodcast-1.master.mp3")
}

func runEpidatorBinaryTrack(t *testing.T, bin, workDir string, env []string, trackName string) (string, error) {
	t.Helper()
	cmd := exec.Command(bin, trackName)
	cmd.Dir = workDir
	cmd.Env = env
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func assertEpisodeYAML(t *testing.T, workDir, coverURL string) {
	t.Helper()

	episodeYAML, err := os.ReadFile(filepath.Join(workDir, "mypodcast-1.yaml"))
	if err != nil {
		t.Fatalf("read episode YAML: %v", err)
	}

	var details map[string]interface{}
	if err := yaml.Unmarshal(episodeYAML, &details); err != nil {
		t.Fatalf("parse episode YAML: %v", err)
	}

	want := map[string]interface{}{
		"album":          "My Podcast",
		"artist":         "Me",
		"bucket":         "mypodcast-episodes",
		"cover":          coverURL,
		"distributionID": "XXXXXXXXX",
		"episodeURL":     "https://my.podcast.com/podcast/mypodcast-1.mp3",
		"image":          "https://my.podcast.com/images/image.png",
		"intro":          "https://my.podcast.com/media/intro.mp3",
		"master":         "https://my.podcast.com/masters/mypodcast-1.master.mp3",
		"summary":        "In this episode I'll talk about my podcast.",
		"title":          "Podcast 1 - My Podcast",
		"trackNo":        1,
	}
	for key, expected := range want {
		if details[key] != expected {
			t.Errorf("episode YAML %s = %#v, want %#v", key, details[key], expected)
		}
	}

	links, ok := details["links"].([]interface{})
	if !ok {
		t.Fatalf("links type = %T, want []interface{}", details["links"])
	}
	if len(links) != 1 || links[0] != "One mentioned link - https://my.podcast.com/referrals" {
		t.Errorf("links = %#v, want the fixture referral link", details["links"])
	}
	if _, ok := details["pubDate"]; !ok {
		t.Error("episode YAML is missing pubDate")
	}
}

func assertGeneratedConfig(t *testing.T, workDir string) {
	t.Helper()

	configFile, err := os.ReadFile(filepath.Join(workDir, "data", "cfg", "config.cfg"))
	if err != nil {
		t.Fatalf("read generated config.cfg: %v", err)
	}
	configText := string(configFile)
	for _, line := range []string{
		"podcast_file   = https://my.podcast.com/masters/mypodcast-1.master.mp3",
		"song_file      = https://my.podcast.com/media/intro.mp3",
		"cover_file     = files/cover.png",
		"final_file     = podcast/mypodcast-1.mp3",
		"podcast_bucket = mypodcast-episodes",
		"title   = Podcast 1 - My Podcast",
		"artist  = Me",
		"album   = My Podcast",
		"track   = 1",
		"year    = " + time.Now().Format("2006"),
		"comment = In this episode I'll talk about my podcast.",
	} {
		if !strings.Contains(configText, line) {
			t.Errorf("config.cfg missing %q:\n%s", line, configText)
		}
	}
}

func assertGeneratedLayout(t *testing.T, workDir string) {
	t.Helper()

	cover, err := os.ReadFile(filepath.Join(workDir, "data", "files", "cover.png"))
	if err != nil {
		t.Fatalf("read downloaded cover: %v", err)
	}
	if string(cover) != "cover-png-fixture" {
		t.Errorf("downloaded cover = %q, want fixture bytes", cover)
	}

	for _, directory := range []string{
		"data",
		filepath.Join("data", "aws"),
		filepath.Join("data", "cfg"),
		filepath.Join("data", "files"),
		filepath.Join("data", "podcast"),
	} {
		info, err := os.Stat(filepath.Join(workDir, directory))
		if err != nil {
			t.Errorf("expected directory %s: %v", directory, err)
			continue
		}
		if !info.IsDir() {
			t.Errorf("%s is not a directory", directory)
		}
	}
}

func TestEpidatorBinaryLocalScriptFixture(t *testing.T) {
	root := repoRoot(t)
	bin := buildEpidatorBinary(t)
	server := startLocalPodcastServer(t)
	workDir := t.TempDir()
	podcastYAML := writeLocalPodcastYAML(t, workDir, server.URL)
	scriptHTML := filepath.Join(root, "test_data", "episode-script.html")

	output, err := runEpidatorBinary(
		t,
		bin,
		workDir,
		epidatorEnv(podcastYAML, scriptHTML),
	)
	if err != nil {
		t.Fatalf("documented epidator command: %v\n%s", err, output)
	}

	assertEpisodeYAML(t, workDir, server.URL+"/media/cover.png")
	assertGeneratedConfig(t, workDir)
	assertGeneratedLayout(t, workDir)
}

func TestEpidatorBinaryMP4MasterPublishesMP3(t *testing.T) {
	root := repoRoot(t)
	bin := buildEpidatorBinary(t)
	server := startLocalPodcastServer(t)
	workDir := t.TempDir()
	podcastYAML := writeLocalPodcastYAML(t, workDir, server.URL)
	scriptHTML := filepath.Join(root, "test_data", "episode-script.html")

	output, err := runEpidatorBinaryTrack(
		t,
		bin,
		workDir,
		epidatorEnv(podcastYAML, scriptHTML),
		"mypodcast-1.master.mp4",
	)
	if err != nil {
		t.Fatalf("epidator MP4 master: %v\n%s", err, output)
	}

	episodeYAML, err := os.ReadFile(filepath.Join(workDir, "mypodcast-1.yaml"))
	if err != nil {
		t.Fatalf("read episode YAML: %v", err)
	}
	var details map[string]interface{}
	if err := yaml.Unmarshal(episodeYAML, &details); err != nil {
		t.Fatalf("parse episode YAML: %v", err)
	}
	if details["master"] != "https://my.podcast.com/masters/mypodcast-1.master.mp4" {
		t.Errorf("master = %#v, want the MP4 master URL", details["master"])
	}
	if details["episodeURL"] != "https://my.podcast.com/podcast/mypodcast-1.mp3" {
		t.Errorf("episodeURL = %#v, want the published MP3 URL", details["episodeURL"])
	}

	configFile, err := os.ReadFile(filepath.Join(workDir, "data", "cfg", "config.cfg"))
	if err != nil {
		t.Fatalf("read generated config.cfg: %v", err)
	}
	configText := string(configFile)
	if !strings.Contains(configText, "podcast_file   = https://my.podcast.com/masters/mypodcast-1.master.mp4") {
		t.Errorf("config.cfg should keep the MP4 master URL:\n%s", configText)
	}
	if !strings.Contains(configText, "final_file     = podcast/mypodcast-1.mp3") {
		t.Errorf("config.cfg should publish an MP3 final file:\n%s", configText)
	}
}

func TestEpidatorBinaryMissingLocalScriptFixture(t *testing.T) {
	bin := buildEpidatorBinary(t)
	server := startLocalPodcastServer(t)
	workDir := t.TempDir()
	podcastYAML := writeLocalPodcastYAML(t, workDir, server.URL)
	missing := filepath.Join(workDir, "missing-script.html")

	output, err := runEpidatorBinary(
		t,
		bin,
		workDir,
		epidatorEnv(podcastYAML, missing),
	)
	if err == nil {
		t.Fatalf("expected epidator to fail for a missing local script fixture\n%s", output)
	}
	if !strings.Contains(output, "unable to read local script file") {
		t.Errorf("output = %q, want missing local script fixture", output)
	}
	if _, err := os.Stat(filepath.Join(workDir, "mypodcast-1.yaml")); !os.IsNotExist(err) {
		t.Errorf("episode YAML should not be written when the script fixture is missing")
	}
}

func TestEpidatorBinaryDriveFailureWithoutOverride(t *testing.T) {
	bin := buildEpidatorBinary(t)
	server := startLocalPodcastServer(t)
	workDir := t.TempDir()
	podcastYAML := writeLocalPodcastYAML(t, workDir, server.URL)

	output, err := runEpidatorBinary(
		t,
		bin,
		workDir,
		epidatorEnv(podcastYAML, ""),
	)
	if err == nil {
		t.Fatalf("expected epidator to fail on the Drive path without credentials\n%s", output)
	}
	if !strings.Contains(output, "no credentials file specified") {
		t.Errorf("output = %q, want the current Drive credentials failure", output)
	}
	if _, err := os.Stat(filepath.Join(workDir, "mypodcast-1.yaml")); !os.IsNotExist(err) {
		t.Errorf("episode YAML should not be written when Drive credentials are missing")
	}
}
