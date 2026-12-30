package appu

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/api/drive/v3"
)

var (
	originalGetScript  = GetScript
	originalGetFeed    = GetFeed
	originalGetPubDate = GetPubDate
)

func restoreEpidatorHooks(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		GetScript = originalGetScript
		GetFeed = originalGetFeed
		GetPubDate = originalGetPubDate
	})
}

func writePodcastYAML(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "podcast.yaml")
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write podcast YAML: %v", err)
	}
	return path
}

func MockGetScript(expected, output string) func(string) (string, error) {
	return func(episodeScriptHook string) (string, error) {
		if episodeScriptHook != expected {
			return "", fmt.Errorf("document not found. Query was \"name contains '%s'\"", episodeScriptHook)
		}

		return output, nil
	}
}

func MockGetFeed(output string) func(string) (string, error) {
	return func(string) (string, error) {
		return output, nil
	}
}

func MockNow(output time.Time) func() time.Time {
	return func() time.Time {
		return output
	}
}

func TestGetEpisodeDetails(t *testing.T) {
	tc := []struct {
		inputTrackName    string
		episodeScriptHook string
		inputYAMLFile     string
		script            string
		feed              string
		expectedOutput    map[string]interface{}
	}{
		{
			"mypodcast-1.master.mp3",
			"Podcast 1",
			"../../podcast.yaml.sample",
			`<html><body>
			<p><span style="font-size:24pt;">Podcast 1 - My Podcast</span></p>
			<p><span><img src="https://my.podcast.com/images/image.png"/></span></p>
			<p style="color:#666666;">In this episode I'll talk about my podcast.</p>
			<ul>
			  <li>One mentioned link - https://my.podcast.com/referrals</li>
			</ul>
			</html></body>`,
			`<rss>
			</rss>`,
			map[string]interface{}{
				"album":  "My Podcast",
				"artist": "Me",
				"cover":  "https://my.podcast.com/media/cover.png",
				"image":  "https://my.podcast.com/images/image.png",
				"intro":  "https://my.podcast.com/media/intro.mp3",
				"links": []string{
					"One mentioned link - https://my.podcast.com/referrals",
				},
				"master":         "https://my.podcast.com/masters/mypodcast-1.master.mp3",
				"pubDate":        time.Now(),
				"summary":        "In this episode I'll talk about my podcast.",
				"title":          "Podcast 1 - My Podcast",
				"trackNo":        1,
				"bucket":         "mypodcast-episodes",
				"episodeURL":     "https://my.podcast.com/podcast/mypodcast-1.mp3",
				"distributionID": "XXXXXXXXX",
			},
		},
		{
			"mypodcast-1.master.mp4",
			"Podcast 1",
			"../../podcast.yaml.sample",
			`<html><body>
			<p><span style="font-size:24pt;">Podcast 1 - My Podcast</span></p>
			<p><span><img src="https://my.podcast.com/images/image.png"/></span></p>
			<p style="color:#666666;">In this episode I'll talk about my podcast.</p>
			<ul>
			  <li>One mentioned link - https://my.podcast.com/referrals</li>
			</ul>
			</html></body>`,
			`<rss>
			</rss>`,
			map[string]interface{}{
				"album":  "My Podcast",
				"artist": "Me",
				"cover":  "https://my.podcast.com/media/cover.png",
				"image":  "https://my.podcast.com/images/image.png",
				"intro":  "https://my.podcast.com/media/intro.mp3",
				"links": []string{
					"One mentioned link - https://my.podcast.com/referrals",
				},
				"master":         "https://my.podcast.com/masters/mypodcast-1.master.mp4",
				"pubDate":        time.Now(),
				"summary":        "In this episode I'll talk about my podcast.",
				"title":          "Podcast 1 - My Podcast",
				"trackNo":        1,
				"bucket":         "mypodcast-episodes",
				"episodeURL":     "https://my.podcast.com/podcast/mypodcast-1.mp3",
				"distributionID": "XXXXXXXXX",
			},
		},
		{
			"mypodcast-collaboration1.master.mp3",
			"Collaboration 1",
			"../../podcast.yaml.sample",
			`<html><body>
			<p><span style="font-size:24pt;">Collaboration 1 - My friend's episode</span></p>
			<p style="color:#666666;">In this collaboration, I'm hosting my friend's episode.</p>
			<ul>
			<li>One mentioned link - https://my.podcast.com/referrals</li>
			<li>Another mentioned link - https://my.podcast.com/patreon</li>
			</ul>
			</html></body>`,
			`<rss>
			<item></item>
			</rss>`,
			map[string]interface{}{
				"album":  "My Podcast",
				"artist": "Me",
				"cover":  "https://my.podcast.com/media/cover.png",
				"image":  "",
				"intro":  "https://my.podcast.com/media/intro.mp3",
				"links": []string{
					"One mentioned link - https://my.podcast.com/referrals",
					"Another mentioned link - https://my.podcast.com/patreon",
				},
				"master":         "https://my.podcast.com/masters/mypodcast-collaboration1.master.mp3",
				"pubDate":        time.Now(),
				"summary":        "In this collaboration, I'm hosting my friend's episode.",
				"title":          "Collaboration 1 - My friend's episode",
				"trackNo":        2,
				"bucket":         "mypodcast-episodes",
				"episodeURL":     "https://my.podcast.com/podcast/mypodcast-collaboration1.mp3",
				"distributionID": "XXXXXXXXX",
			},
		},
	}

	restoreEpidatorHooks(t)

	for _, tt := range tc {
		GetScript = MockGetScript(tt.episodeScriptHook, tt.script)
		GetFeed = MockGetFeed(tt.feed)
		GetPubDate = MockNow(tt.expectedOutput["pubDate"].(time.Time))

		ed, err := GetEpisodeDetails(tt.inputTrackName, tt.inputYAMLFile)
		if err != nil {
			t.Error("Unexpected error:", err)
		} else {
			for k, v := range tt.expectedOutput {
				if k != "links" {
					if ed[k] != v {
						t.Errorf("Unmatching output for %s. Got '%s', expected '%s'", k, ed[k], v)
					}
				} else {
					if len(ed[k].([]string)) != len(v.([]string)) {
						t.Errorf("Unmatching number of elements for %s, %s and %s", k, ed[k], v)
					} else {
						for i, l := range v.([]string) {
							if ed[k].([]string)[i] != l {
								t.Errorf("Unmatching output for %s[%d]. Got '%s', expected '%s'", k, i, ed[k].([]string)[i], l)
							}
						}
					}
				}
			}
		}
	}
}

func TestGetEpisodeDetailsMissingPodcastYAML(t *testing.T) {
	_, err := GetEpisodeDetails(
		"mypodcast-1.master.mp3",
		filepath.Join(t.TempDir(), "missing.yaml"),
	)
	if err == nil {
		t.Fatal("expected GetEpisodeDetails to fail for a missing podcast YAML")
	}
}

func TestGetEpisodeDetailsInvalidPodcastYAML(t *testing.T) {
	yamlPath := writePodcastYAML(t, "feedURL: [unterminated\n")

	_, err := GetEpisodeDetails("mypodcast-1.master.mp3", yamlPath)
	if err == nil {
		t.Fatal("expected GetEpisodeDetails to fail for invalid podcast YAML")
	}
}

func TestGetEpisodeDetailsScriptDownloadError(t *testing.T) {
	restoreEpidatorHooks(t)
	GetScript = func(string) (string, error) {
		return "", errors.New("script download failed")
	}
	GetFeed = MockGetFeed("<rss></rss>")

	_, err := GetEpisodeDetails("mypodcast-1.master.mp3", "../../podcast.yaml.sample")
	if err == nil {
		t.Fatal("expected GetEpisodeDetails to fail when the script download fails")
	}
	if !strings.Contains(err.Error(), "script download failed") {
		t.Errorf("error = %q, want script download failure", err)
	}
}

func TestGetEpisodeDetailsFeedDownloadError(t *testing.T) {
	restoreEpidatorHooks(t)
	GetScript = MockGetScript("Podcast 1", `<html><body>
			<p><span style="font-size:24pt;">Podcast 1 - My Podcast</span></p>
			<p style="color:#666666;">In this episode I'll talk about my podcast.</p>
			</body></html>`)
	GetFeed = func(string) (string, error) {
		return "", errors.New("feed download failed")
	}

	_, err := GetEpisodeDetails("mypodcast-1.master.mp3", "../../podcast.yaml.sample")
	if err == nil {
		t.Fatal("expected GetEpisodeDetails to fail when the feed download fails")
	}
	if !strings.Contains(err.Error(), "feed download failed") {
		t.Errorf("error = %q, want feed download failure", err)
	}
}

func TestEpisodeScriptHooksDefaultAndCollaboration(t *testing.T) {
	restoreEpidatorHooks(t)
	GetFeed = MockGetFeed("<rss></rss>")
	GetPubDate = MockNow(time.Date(2026, 12, 21, 8, 0, 0, 0, time.UTC))

	script := `<html><body>
			<p><span style="font-size:24pt;">Episode title</span></p>
			<p style="color:#666666;">Episode summary.</p>
			</body></html>`

	cases := []struct {
		trackName string
		wantHook  string
	}{
		{"mypodcast-1.master.mp3", "Podcast 1"},
		{"mypodcast-collaboration1.master.mp3", "Collaboration 1"},
	}

	for _, tc := range cases {
		var gotHook string
		GetScript = func(episodeScriptHook string) (string, error) {
			gotHook = episodeScriptHook
			return script, nil
		}

		details, err := GetEpisodeDetails(tc.trackName, "../../podcast.yaml.sample")
		if err != nil {
			t.Fatalf("GetEpisodeDetails(%q): %v", tc.trackName, err)
		}
		if gotHook != tc.wantHook {
			t.Errorf("script hook for %q = %q, want %q", tc.trackName, gotHook, tc.wantHook)
		}
		if details["title"] != "Episode title" {
			t.Errorf("title for %q = %q, want Episode title", tc.trackName, details["title"])
		}
	}
}

func TestGetEpisodeDetailsMissingImageAndLinks(t *testing.T) {
	restoreEpidatorHooks(t)
	GetScript = MockGetScript("Podcast 1", `<html><body>
			<p><span style="font-size:24pt;">Podcast 1 - My Podcast</span></p>
			<p style="color:#666666;">In this episode I'll talk about my podcast.</p>
			</body></html>`)
	GetFeed = MockGetFeed("<rss></rss>")
	GetPubDate = MockNow(time.Date(2026, 12, 21, 8, 0, 0, 0, time.UTC))

	details, err := GetEpisodeDetails("mypodcast-1.master.mp3", "../../podcast.yaml.sample")
	if err != nil {
		t.Fatalf("GetEpisodeDetails: %v", err)
	}
	if details["image"] != "" {
		t.Errorf("image = %q, want empty string when the image node is missing", details["image"])
	}
	links, ok := details["links"].([]string)
	if !ok {
		t.Fatalf("links type = %T, want []string", details["links"])
	}
	if len(links) != 0 {
		t.Errorf("links = %v, want empty list when no link nodes match", links)
	}
	if details["title"] != "Podcast 1 - My Podcast" {
		t.Errorf("title = %q, want the happy-path title", details["title"])
	}
}

func TestGetEpisodeDetailsMissingTitlePanics(t *testing.T) {
	restoreEpidatorHooks(t)
	GetScript = MockGetScript("Podcast 1", `<html><body>
			<p style="color:#666666;">In this episode I'll talk about my podcast.</p>
			</body></html>`)
	GetFeed = MockGetFeed("<rss></rss>")

	defer func() {
		if recover() == nil {
			t.Fatal("expected the current missing title hook to panic")
		}
	}()

	_, _ = GetEpisodeDetails("mypodcast-1.master.mp3", "../../podcast.yaml.sample")
}

func TestTooManyDriveResults(t *testing.T) {
	err := tooManyResults([]*drive.File{
		{Name: "Podcast 1"},
		{Name: "Podcast 1 copy"},
	})
	if err == nil {
		t.Fatal("expected tooManyResults to return an error")
	}
	if !strings.Contains(err.Error(), "query returns too many documents (2)") {
		t.Errorf("error = %q, want too many documents", err)
	}
}

func TestGetScriptMissingCredentials(t *testing.T) {
	restoreEpidatorHooks(t)
	GetScript = originalGetScript
	t.Setenv("SCRIPT_HTML", "")
	t.Setenv("DRIVE_CREDENTIALS_FILE", "")

	_, err := GetScript("Podcast 1")
	if err == nil {
		t.Fatal("expected GetScript to fail without Drive credentials")
	}
	if !strings.Contains(err.Error(), "no credentials file specified") {
		t.Errorf("error = %q, want missing credentials file", err)
	}
}

func TestGetScriptUnreadableCredentialsFile(t *testing.T) {
	restoreEpidatorHooks(t)
	GetScript = originalGetScript
	t.Setenv("SCRIPT_HTML", "")
	t.Setenv("DRIVE_CREDENTIALS_FILE", filepath.Join(t.TempDir(), "missing.json"))

	_, err := GetScript("Podcast 1")
	if err == nil {
		t.Fatal("expected GetScript to fail for an unreadable credentials file")
	}
	if !strings.Contains(err.Error(), "unable to read client secret file") {
		t.Errorf("error = %q, want unreadable credentials file", err)
	}
}

func TestGetScriptReadsLocalHTMLFixture(t *testing.T) {
	restoreEpidatorHooks(t)
	GetScript = originalGetScript
	t.Setenv("DRIVE_CREDENTIALS_FILE", "")

	scriptPath := filepath.Join("..", "..", "test_data", "episode-script.html")
	want, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatalf("read local script fixture: %v", err)
	}
	t.Setenv("SCRIPT_HTML", scriptPath)

	got, err := GetScript("Podcast 1")
	if err != nil {
		t.Fatalf("GetScript local fixture: %v", err)
	}
	if got != string(want) {
		t.Errorf("GetScript local fixture = %q, want fixture contents", got)
	}
}

func TestGetScriptMissingLocalHTMLFixture(t *testing.T) {
	restoreEpidatorHooks(t)
	GetScript = originalGetScript
	t.Setenv("DRIVE_CREDENTIALS_FILE", "")
	missing := filepath.Join(t.TempDir(), "missing-script.html")
	t.Setenv("SCRIPT_HTML", missing)

	_, err := GetScript("Podcast 1")
	if err == nil {
		t.Fatal("expected GetScript to fail for a missing local script fixture")
	}
	if !strings.Contains(err.Error(), "unable to read local script file") {
		t.Errorf("error = %q, want missing local script fixture", err)
	}
	if !strings.Contains(err.Error(), missing) {
		t.Errorf("error = %q, want missing fixture path", err)
	}
}
