package appu

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/beevik/etree"
	"github.com/eduncan911/podcast"
)

func MockGetEpisodeLength(length int, err error) func(string) (int, error) {
	return func(string) (int, error) {
		if err != nil {
			return 0, err
		}
		return length, nil
	}
}

func TestCreateFeedItem(t *testing.T) {
	FakeDate, err := time.Parse("2006-01-02T15:04:05.999999999Z07:00", "2021-09-10T17:21:37.771516069+02:00")
	if err != nil {
		t.Errorf("Error parsing fake date: %v", err)
	}
	originalGetEpisodeLength := GetEpisodeLength
	GetEpisodeLength = MockGetEpisodeLength(1900000, nil)
	t.Cleanup(func() {
		GetEpisodeLength = originalGetEpisodeLength
	})

	tcs := []struct {
		Config                                                                 *Config
		Title, Link, GUID, Description, PubDate, EnclosureLength, EnclosureURL string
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
				Master:     "https://my.podcast.com/masters/mypodcast-1.master.mp3",
				PubDate:    FakeDate,
				Summary:    "In this episode I'll talk about my podcast.",
				Title:      "Podcast 1 - My Podcast",
				TrackNo:    1,
				EpisodeURL: "https://my.podcast.com/podcast/mypodcast-1.mp3",
			},
			"Podcast 1 - My Podcast",
			"https://my.podcast.com/podcast/mypodcast-1.mp3",
			"https://my.podcast.com/podcast/mypodcast-1.mp3",
			"In this episode I'll talk about my podcast.\nOne mentioned link - https://my.podcast.com/referrals\n",
			FakeDate.Format(time.RFC1123Z),
			"1900000",
			"https://my.podcast.com/podcast/mypodcast-1.mp3",
		},
	}

	for _, tc := range tcs {
		newEpisodeTag, err := CreateFeedItem(tc.Config)
		if err != nil {
			t.Errorf("Unexpected error creating feed item: %v", err)
			continue
		}

		if newEpisodeTag.Tag != "item" {
			t.Errorf("wrong tag '%s', expected 'item'", newEpisodeTag.Tag)
		}
		assertFeedItemText(t, newEpisodeTag, "title", tc.Title)
		assertFeedItemText(t, newEpisodeTag, "link", tc.Link)
		assertFeedItemText(t, newEpisodeTag, "guid", tc.GUID)
		assertFeedItemText(t, newEpisodeTag, "description", tc.Description)
		assertFeedItemText(t, newEpisodeTag, "pubDate", tc.PubDate)
		enclosure := newEpisodeTag.SelectElement("enclosure")
		if enclosure == nil {
			t.Fatal("expected enclosure element")
		}
		if got := enclosure.SelectAttrValue("length", ""); got != tc.EnclosureLength {
			t.Errorf("enclosure length = %q, want %q", got, tc.EnclosureLength)
		}
		if got := enclosure.SelectAttrValue("type", ""); got != "audio/mpeg" {
			t.Errorf("enclosure type = %q, want audio/mpeg", got)
		}
		if got := enclosure.SelectAttrValue("url", ""); got != tc.EnclosureURL {
			t.Errorf("enclosure url = %q, want %q", got, tc.EnclosureURL)
		}
	}
}

func TestAddNewEpisodeUpdatesExistingGUID(t *testing.T) {
	originalGetEpisodeLength := GetEpisodeLength
	GetEpisodeLength = MockGetEpisodeLength(1900000, nil)
	t.Cleanup(func() {
		GetEpisodeLength = originalGetEpisodeLength
	})

	episodeURL := "https://podcast.example.com/episodes/109.mp3"
	feedPath := writeFeedFixture(t, sampleFeedXML(`
    <item>
      <title>Old title</title>
      <guid>`+episodeURL+`</guid>
      <description>Old description</description>
      <pubDate>Thu, 17 Dec 2026 08:35:50 +0000</pubDate>
      <enclosure url="`+episodeURL+`" length="10" type="audio/mpeg"/>
    </item>`))

	cfg := &Config{
		EpisodeURL: episodeURL,
		Title:      "EDyO 109 - Corrected title",
		Summary:    "Updated episode notes",
		PubDate:    time.Date(2026, 12, 17, 9, 37, 50, 0, time.UTC),
	}
	feed, err := ReadXML(cfg, feedPath)
	if err != nil {
		t.Fatalf("read feed: %v", err)
	}
	if err := AddNewEpisode(cfg, feed); err != nil {
		t.Fatalf("AddNewEpisode: %v", err)
	}

	if len(feed.Items) != 1 {
		t.Fatalf("feed item count = %d, want 1", len(feed.Items))
	}
	if feed.Items[0].GUID != episodeURL {
		t.Errorf("GUID = %q, want %q", feed.Items[0].GUID, episodeURL)
	}
	if feed.Items[0].Title != cfg.Title {
		t.Errorf("title = %q, want %q", feed.Items[0].Title, cfg.Title)
	}
}

func TestAddNewEpisodeAppendsNewGUID(t *testing.T) {
	originalGetEpisodeLength := GetEpisodeLength
	GetEpisodeLength = MockGetEpisodeLength(1900000, nil)
	t.Cleanup(func() {
		GetEpisodeLength = originalGetEpisodeLength
	})

	feedPath := writeFeedFixture(t, sampleFeedXML(`
    <item>
      <title>Earlier episode</title>
      <guid>https://podcast.example.com/episodes/108.mp3</guid>
      <description>Keep this one</description>
      <pubDate>Thu, 10 Dec 2026 08:35:50 +0000</pubDate>
      <enclosure url="https://podcast.example.com/episodes/108.mp3" length="10" type="audio/mpeg"/>
    </item>`))

	cfg := &Config{
		EpisodeURL: "https://podcast.example.com/episodes/109.mp3",
		Title:      "EDyO 109 - New episode",
		Summary:    "New episode notes",
		PubDate:    time.Date(2026, 12, 17, 9, 37, 50, 0, time.UTC),
	}
	feed, err := ReadXML(cfg, feedPath)
	if err != nil {
		t.Fatalf("read feed: %v", err)
	}
	if err := AddNewEpisode(cfg, feed); err != nil {
		t.Fatalf("AddNewEpisode: %v", err)
	}

	if len(feed.Items) != 2 {
		t.Fatalf("feed item count = %d, want 2", len(feed.Items))
	}
	if feed.Items[0].GUID != "https://podcast.example.com/episodes/108.mp3" {
		t.Errorf("first GUID = %q, want the existing episode", feed.Items[0].GUID)
	}
	if feed.Items[1].GUID != cfg.EpisodeURL {
		t.Errorf("second GUID = %q, want %q", feed.Items[1].GUID, cfg.EpisodeURL)
	}
	if feed.Items[1].Title != cfg.Title {
		t.Errorf("new title = %q, want %q", feed.Items[1].Title, cfg.Title)
	}
}

func assertFeedItemText(t *testing.T, item *etree.Element, tag, want string) {
	t.Helper()
	element := item.SelectElement(tag)
	if element == nil {
		t.Errorf("missing %s element", tag)
		return
	}
	if got := element.Text(); got != want {
		t.Errorf("%s = %q, want %q", tag, got, want)
	}
}

func TestUpsertEpisodeReplacesDuplicateGUIDsFromFeed(t *testing.T) {
	originalGetEpisodeLength := GetEpisodeLength
	GetEpisodeLength = MockGetEpisodeLength(1900000, nil)
	t.Cleanup(func() {
		GetEpisodeLength = originalGetEpisodeLength
	})

	episodeURL := "https://podcast.example.com/episodes/109.mp3"
	feedXML := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd">
  <channel>
    <title>Example Podcast</title>
    <link>https://podcast.example.com</link>
    <description>Example feed</description>
    <itunes:owner><itunes:name>Host</itunes:name><itunes:email>host@example.com</itunes:email></itunes:owner>
    <item><title>Earlier episode</title><guid>https://podcast.example.com/episodes/108.mp3</guid><description>Keep this one</description><pubDate>Thu, 10 Dec 2026 08:35:50 +0000</pubDate><enclosure url="https://podcast.example.com/episodes/108.mp3" length="10" type="audio/mpeg"/></item>
    <item><title>Old title</title><guid>` + episodeURL + `</guid><description>Old description</description><pubDate>Thu, 17 Dec 2026 08:35:50 +0000</pubDate><enclosure url="` + episodeURL + `" length="10" type="audio/mpeg"/></item>
    <item><title>Duplicate title</title><guid>` + episodeURL + `</guid><description>Duplicate description</description><pubDate>Thu, 17 Dec 2026 08:35:50 +0000</pubDate><enclosure url="` + episodeURL + `" length="10" type="audio/mpeg"/></item>
    <item><title>Later episode</title><guid>https://podcast.example.com/episodes/110.mp3</guid><description>Keep this later one</description><pubDate>Thu, 18 Dec 2026 08:35:50 +0000</pubDate><enclosure url="https://podcast.example.com/episodes/110.mp3" length="10" type="audio/mpeg"/></item>
  </channel>
</rss>`

	feedPath := filepath.Join(t.TempDir(), "feed.xml")
	if err := os.WriteFile(feedPath, []byte(feedXML), 0600); err != nil {
		t.Fatalf("write feed fixture: %v", err)
	}

	pubDate := time.Date(2026, 12, 17, 9, 37, 50, 0, time.UTC)
	cfg := &Config{
		EpisodeURL: episodeURL,
		Title:      "EDyO 109 - Corrected title",
		Summary:    "Updated episode notes",
		Links:      []string{"https://example.com/notes"},
		PubDate:    pubDate,
	}
	feed, err := ReadXML(cfg, feedPath)
	if err != nil {
		t.Fatalf("read feed: %v", err)
	}
	if err := UpsertEpisode(cfg, feed); err != nil {
		t.Fatalf("upsert episode: %v", err)
	}

	var matches []*podcast.Item
	var unrelatedFound bool
	for _, item := range feed.Items {
		if item.GUID == episodeURL {
			matches = append(matches, item)
		}
		if item.GUID == "https://podcast.example.com/episodes/108.mp3" {
			unrelatedFound = true
		}
	}
	if len(matches) != 1 {
		t.Fatalf("expected one item with GUID %q, got %d", episodeURL, len(matches))
	}
	if got, want := matches[0].Title, cfg.Title; got != want {
		t.Errorf("updated title = %q, want %q", got, want)
	}
	if !strings.Contains(matches[0].Description, cfg.Summary) {
		t.Errorf("updated description %q does not contain summary %q", matches[0].Description, cfg.Summary)
	}
	if !unrelatedFound {
		t.Error("upsert removed an unrelated feed item")
	}

	wantGUIDs := []string{
		"https://podcast.example.com/episodes/108.mp3",
		episodeURL,
		"https://podcast.example.com/episodes/110.mp3",
	}
	if len(feed.Items) != len(wantGUIDs) {
		t.Fatalf("feed item count = %d, want %d", len(feed.Items), len(wantGUIDs))
	}
	for i, wantGUID := range wantGUIDs {
		if feed.Items[i].GUID != wantGUID {
			t.Errorf("feed item %d GUID = %q, want %q", i, feed.Items[i].GUID, wantGUID)
		}
	}
}

func writeFeedFixture(t *testing.T, contents string) string {
	t.Helper()
	feedPath := filepath.Join(t.TempDir(), "feed.xml")
	if err := os.WriteFile(feedPath, []byte(contents), 0600); err != nil {
		t.Fatalf("write feed fixture: %v", err)
	}
	return feedPath
}

func sampleFeedXML(items string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd">
  <channel>
    <title>Example Podcast</title>
    <link>https://podcast.example.com</link>
    <description>Example feed</description>
    <itunes:owner><itunes:name>Host</itunes:name><itunes:email>host@example.com</itunes:email></itunes:owner>
` + items + `
  </channel>
</rss>`
}

func TestReadXMLMissingFile(t *testing.T) {
	_, err := ReadXML(&Config{}, filepath.Join(t.TempDir(), "missing.xml"))
	if err == nil {
		t.Fatal("expected ReadXML to fail for a missing feed file")
	}
}

func TestReadXMLInvalidXML(t *testing.T) {
	feedPath := writeFeedFixture(t, "this is not xml")
	_, err := ReadXML(&Config{PubDate: time.Now()}, feedPath)
	if err == nil {
		t.Fatal("expected ReadXML to fail for invalid XML")
	}
}

func TestReadXMLInvalidEnclosureLength(t *testing.T) {
	feedPath := writeFeedFixture(t, sampleFeedXML(`
    <item>
      <title>Broken episode</title>
      <guid>https://podcast.example.com/episodes/broken.mp3</guid>
      <enclosure url="https://podcast.example.com/episodes/broken.mp3" length="not-a-number" type="audio/mpeg"/>
    </item>`))

	_, err := ReadXML(&Config{PubDate: time.Now()}, feedPath)
	if err == nil {
		t.Fatal("expected ReadXML to fail for a non-integer enclosure length")
	}
}

func TestReadXMLFeedWithoutITunesOwner(t *testing.T) {
	feedPath := writeFeedFixture(t, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
  <channel>
    <title>Example Podcast</title>
    <link>https://podcast.example.com</link>
    <description>Example feed</description>
  </channel>
</rss>`)

	defer func() {
		if recover() == nil {
			t.Fatal("expected the current ReadXML implementation to panic when the feed has no iTunes owner")
		}
	}()

	_, _ = ReadXML(&Config{PubDate: time.Now()}, feedPath)
}

func TestUpsertEpisodeAppendsNewGUID(t *testing.T) {
	originalGetEpisodeLength := GetEpisodeLength
	GetEpisodeLength = MockGetEpisodeLength(1900000, nil)
	t.Cleanup(func() {
		GetEpisodeLength = originalGetEpisodeLength
	})

	feedPath := writeFeedFixture(t, sampleFeedXML(`
    <item>
      <title>Earlier episode</title>
      <guid>https://podcast.example.com/episodes/108.mp3</guid>
      <description>Keep this one</description>
      <pubDate>Thu, 10 Dec 2026 08:35:50 +0000</pubDate>
      <enclosure url="https://podcast.example.com/episodes/108.mp3" length="10" type="audio/mpeg"/>
    </item>`))

	cfg := &Config{
		EpisodeURL: "https://podcast.example.com/episodes/109.mp3",
		Title:      "EDyO 109 - New episode",
		Summary:    "New episode notes",
		PubDate:    time.Date(2026, 12, 17, 9, 37, 50, 0, time.UTC),
	}
	feed, err := ReadXML(cfg, feedPath)
	if err != nil {
		t.Fatalf("read feed: %v", err)
	}
	if err := UpsertEpisode(cfg, feed); err != nil {
		t.Fatalf("upsert episode: %v", err)
	}

	if len(feed.Items) != 2 {
		t.Fatalf("feed item count = %d, want 2", len(feed.Items))
	}
	if feed.Items[0].GUID != "https://podcast.example.com/episodes/108.mp3" {
		t.Errorf("first GUID = %q, want the existing episode", feed.Items[0].GUID)
	}
	if feed.Items[1].GUID != cfg.EpisodeURL {
		t.Errorf("second GUID = %q, want %q", feed.Items[1].GUID, cfg.EpisodeURL)
	}
	if feed.Items[1].Title != cfg.Title {
		t.Errorf("new title = %q, want %q", feed.Items[1].Title, cfg.Title)
	}
}

func TestUpsertEpisodeLengthLookupError(t *testing.T) {
	originalGetEpisodeLength := GetEpisodeLength
	GetEpisodeLength = MockGetEpisodeLength(0, errors.New("length lookup failed"))
	t.Cleanup(func() {
		GetEpisodeLength = originalGetEpisodeLength
	})

	err := UpsertEpisode(&Config{EpisodeURL: "https://podcast.example.com/episodes/109.mp3"}, &podcast.Podcast{})
	if err == nil {
		t.Fatal("expected UpsertEpisode to fail when length lookup fails")
	}
}

func TestCreateFeedItemLengthLookupError(t *testing.T) {
	originalGetEpisodeLength := GetEpisodeLength
	GetEpisodeLength = MockGetEpisodeLength(0, errors.New("length lookup failed"))
	t.Cleanup(func() {
		GetEpisodeLength = originalGetEpisodeLength
	})

	_, err := CreateFeedItem(&Config{EpisodeURL: "https://podcast.example.com/episodes/109.mp3"})
	if err == nil {
		t.Fatal("expected CreateFeedItem to fail when length lookup fails")
	}
}

func TestWriteXMLIncludesUpdatedEpisode(t *testing.T) {
	originalGetEpisodeLength := GetEpisodeLength
	GetEpisodeLength = MockGetEpisodeLength(1900000, nil)
	t.Cleanup(func() {
		GetEpisodeLength = originalGetEpisodeLength
	})

	feedPath := writeFeedFixture(t, sampleFeedXML(`
    <item>
      <title>Earlier episode</title>
      <guid>https://podcast.example.com/episodes/108.mp3</guid>
      <description>Keep this one</description>
      <pubDate>Thu, 10 Dec 2026 08:35:50 +0000</pubDate>
      <enclosure url="https://podcast.example.com/episodes/108.mp3" length="10" type="audio/mpeg"/>
    </item>`))

	cfg := &Config{
		EpisodeURL: "https://podcast.example.com/episodes/109.mp3",
		Title:      "EDyO 109 - New episode",
		Summary:    "New episode notes",
		PubDate:    time.Date(2026, 12, 17, 9, 37, 50, 0, time.UTC),
	}
	feed, err := ReadXML(cfg, feedPath)
	if err != nil {
		t.Fatalf("read feed: %v", err)
	}
	if err := UpsertEpisode(cfg, feed); err != nil {
		t.Fatalf("upsert episode: %v", err)
	}

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	originalStdout := os.Stdout
	os.Stdout = writer
	WriteXML(feed)
	writer.Close()
	os.Stdout = originalStdout

	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read WriteXML output: %v", err)
	}
	xmlOutput := string(output)
	if !strings.Contains(xmlOutput, cfg.Title) {
		t.Errorf("WriteXML output does not contain title %q:\n%s", cfg.Title, xmlOutput)
	}
	if !strings.Contains(xmlOutput, cfg.EpisodeURL) {
		t.Errorf("WriteXML output does not contain episode URL %q:\n%s", cfg.EpisodeURL, xmlOutput)
	}
	if !strings.Contains(xmlOutput, "Earlier episode") {
		t.Errorf("WriteXML output dropped the existing episode:\n%s", xmlOutput)
	}
}
