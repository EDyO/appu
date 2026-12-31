package appu

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func validRSSFeed() string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
  <channel>
    <title>Example Podcast</title>
    <link>https://podcast.example.com</link>
    <description>Example feed</description>
    <item>
      <title>Earlier episode</title>
      <guid>https://podcast.example.com/episodes/108.mp3</guid>
      <description>Keep this one</description>
      <pubDate>Thu, 10 Dec 2026 08:35:50 +0000</pubDate>
      <enclosure url="https://podcast.example.com/episodes/108.mp3" length="10" type="audio/mpeg"/>
    </item>
  </channel>
</rss>`
}

func writeFeedFile(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "feed.xml")
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write feed file: %v", err)
	}
	return path
}

func assertLocalErrorContains(t *testing.T, path, want string) {
	t.Helper()
	errors := LocalFeedErrors(path)
	if len(errors) == 0 {
		t.Fatalf("expected local error containing %q", want)
	}
	joined := strings.Join(errors, "\n")
	if !strings.Contains(joined, want) {
		t.Errorf("local errors = %q, want substring %q", joined, want)
	}
}

func TestLocalFeedErrorsAcceptFixture(t *testing.T) {
	path := filepath.Join("..", "..", "test_data", "local-feed.xml")
	if errors := LocalFeedErrors(path); len(errors) != 0 {
		t.Fatalf("local-feed.xml failed local checks: %v", errors)
	}
}

func TestLocalFeedErrorsAcceptValidFeed(t *testing.T) {
	path := writeFeedFile(t, validRSSFeed())
	if errors := LocalFeedErrors(path); len(errors) != 0 {
		t.Fatalf("valid feed failed local checks: %v", errors)
	}
}

func TestLocalFeedErrorsKeepChannelLinkWhenAtomLinkFollows(t *testing.T) {
	path := writeFeedFile(t, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom">
  <channel>
    <title>Example Podcast</title>
    <link>https://podcast.example.com</link>
    <description>Example feed</description>
    <atom:link href="https://podcast.example.com" rel="self" type="application/rss+xml"></atom:link>
    <item>
      <title>Earlier episode</title>
      <guid>https://podcast.example.com/episodes/108.mp3</guid>
      <description>Keep this one</description>
      <pubDate>Thu, 10 Dec 2026 08:35:50 +0000</pubDate>
      <enclosure url="https://podcast.example.com/episodes/108.mp3" length="10" type="audio/mpeg"/>
    </item>
  </channel>
</rss>`)
	if errors := LocalFeedErrors(path); len(errors) != 0 {
		t.Fatalf("feedupdater-style atom:link hid the channel link: %v", errors)
	}
}

func TestLocalFeedErrorsAtomLinkDoesNotReplaceMissingChannelLink(t *testing.T) {
	path := writeFeedFile(t, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom">
  <channel>
    <title>Example Podcast</title>
    <description>Example feed</description>
    <atom:link href="https://podcast.example.com" rel="self" type="application/rss+xml"></atom:link>
  </channel>
</rss>`)
	assertLocalErrorContains(t, path, "channel is missing link")
}

func TestLocalFeedErrorsMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.xml")
	assertLocalErrorContains(t, path, "does not exist")
}

func TestLocalFeedErrorsDirectory(t *testing.T) {
	assertLocalErrorContains(t, t.TempDir(), "is a directory")
}

func TestLocalFeedErrorsInvalidXML(t *testing.T) {
	path := writeFeedFile(t, "<rss><channel></rss>")
	assertLocalErrorContains(t, path, "not well-formed XML")
}

func TestLocalFeedErrorsNotRSS(t *testing.T) {
	path := writeFeedFile(t, `<?xml version="1.0"?><feed><title>Atom</title></feed>`)
	assertLocalErrorContains(t, path, "not an RSS document")
}

func TestLocalFeedErrorsWrongVersion(t *testing.T) {
	path := writeFeedFile(t, strings.Replace(validRSSFeed(), `version="2.0"`, `version="0.91"`, 1))
	assertLocalErrorContains(t, path, "RSS version must be 2.0")
}

func TestLocalFeedErrorsMissingChannel(t *testing.T) {
	path := writeFeedFile(t, `<?xml version="1.0"?><rss version="2.0"></rss>`)
	assertLocalErrorContains(t, path, "missing a channel")
}

func TestLocalFeedErrorsMissingChannelLink(t *testing.T) {
	path := writeFeedFile(t, `<?xml version="1.0"?>
<rss version="2.0">
  <channel>
    <title>Example Podcast</title>
    <description>Example feed</description>
  </channel>
</rss>`)
	assertLocalErrorContains(t, path, "channel is missing link")
}

func TestLocalFeedErrorsMissingChannelFields(t *testing.T) {
	path := writeFeedFile(t, `<?xml version="1.0"?>
<rss version="2.0">
  <channel>
    <title></title>
    <link>https://podcast.example.com</link>
  </channel>
</rss>`)
	errors := strings.Join(LocalFeedErrors(path), "\n")
	if !strings.Contains(errors, "channel is missing title") {
		t.Errorf("errors = %q, want missing channel title", errors)
	}
	if !strings.Contains(errors, "channel is missing description") {
		t.Errorf("errors = %q, want missing channel description", errors)
	}
}

func TestLocalFeedErrorsItemNeedsTitleOrDescription(t *testing.T) {
	path := writeFeedFile(t, `<?xml version="1.0"?>
<rss version="2.0">
  <channel>
    <title>Example Podcast</title>
    <link>https://podcast.example.com</link>
    <description>Example feed</description>
    <item>
      <guid>guid-1</guid>
    </item>
  </channel>
</rss>`)
	assertLocalErrorContains(t, path, "missing both title and description")
}

func TestLocalFeedErrorsItemNeedsGUID(t *testing.T) {
	path := writeFeedFile(t, `<?xml version="1.0"?>
<rss version="2.0">
  <channel>
    <title>Example Podcast</title>
    <link>https://podcast.example.com</link>
    <description>Example feed</description>
    <item>
      <title>Episode</title>
    </item>
  </channel>
</rss>`)
	assertLocalErrorContains(t, path, "missing a GUID")
}

func TestLocalFeedErrorsDuplicateGUIDs(t *testing.T) {
	path := writeFeedFile(t, `<?xml version="1.0"?>
<rss version="2.0">
  <channel>
    <title>Example Podcast</title>
    <link>https://podcast.example.com</link>
    <description>Example feed</description>
    <item>
      <title>One</title>
      <guid>same-guid</guid>
    </item>
    <item>
      <description>Two</description>
      <guid>same-guid</guid>
    </item>
  </channel>
</rss>`)
	assertLocalErrorContains(t, path, "duplicates item 1")
}

func TestLocalFeedErrorsNonIntegerEnclosureLength(t *testing.T) {
	path := writeFeedFile(t, strings.Replace(validRSSFeed(), `length="10"`, `length="10.5"`, 1))
	assertLocalErrorContains(t, path, "is not an integer")
}

func TestLocalFeedErrorsEnclosureMissingFields(t *testing.T) {
	path := writeFeedFile(t, `<?xml version="1.0"?>
<rss version="2.0">
  <channel>
    <title>Example Podcast</title>
    <link>https://podcast.example.com</link>
    <description>Example feed</description>
    <item>
      <title>Episode</title>
      <guid>guid-1</guid>
      <enclosure/>
    </item>
  </channel>
</rss>`)
	errors := strings.Join(LocalFeedErrors(path), "\n")
	for _, want := range []string{"missing url", "missing type", "missing length"} {
		if !strings.Contains(errors, want) {
			t.Errorf("errors = %q, want %q", errors, want)
		}
	}
}

func TestLocalFeedErrorsNonPodcastEnclosureType(t *testing.T) {
	path := writeFeedFile(t, strings.Replace(validRSSFeed(), `type="audio/mpeg"`, `type="audio/mp4"`, 1))
	assertLocalErrorContains(t, path, `type "audio/mp4" is not audio/mpeg`)
}

func TestLocalFeedErrorsInvalidPubDate(t *testing.T) {
	path := writeFeedFile(t, strings.Replace(
		validRSSFeed(),
		"Thu, 10 Dec 2026 08:35:50 +0000",
		"yesterday",
		1,
	))
	assertLocalErrorContains(t, path, "is not an RFC 822 date")
}

func TestLocalFeedErrorsDescriptionOnlyItem(t *testing.T) {
	path := writeFeedFile(t, `<?xml version="1.0"?>
<rss version="2.0">
  <channel>
    <title>Example Podcast</title>
    <link>https://podcast.example.com</link>
    <description>Example feed</description>
    <item>
      <description>Notes only</description>
      <guid>guid-1</guid>
    </item>
  </channel>
</rss>`)
	if errors := LocalFeedErrors(path); len(errors) != 0 {
		t.Fatalf("description-only item failed local checks: %v", errors)
	}
}

func TestFeedValidationFailed(t *testing.T) {
	if (FeedValidation{LocalErrors: []string{"bad"}}).Failed() != true {
		t.Fatal("local errors should fail validation")
	}
	if (FeedValidation{W3CErrors: []string{"bad"}}).Failed() != true {
		t.Fatal("W3C errors should fail validation")
	}
	if (FeedValidation{W3CUnreachable: true, W3CErrors: []string{"ignored"}}).Failed() {
		t.Fatal("unreachable W3C after a local pass should not fail")
	}
	if (FeedValidation{}).Failed() {
		t.Fatal("empty result should pass")
	}
}
