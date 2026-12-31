package main

import (
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/EDyO/appu/pkg/appu"
)

func main() {
	log.SetFlags(0)

	if err := run(os.Args); err != nil {
		log.Fatal(err)
	}
}

// cliMessage keeps the historical log.Fatal text while returning a
// staticcheck-clean error value from run.
type cliMessage string

func (m cliMessage) Error() string {
	return string(m)
}

func cliErrorf(format string, args ...interface{}) error {
	return cliMessage(fmt.Sprintf(format, args...))
}

func podcastYAMLPath() string {
	podcastYAML := os.Getenv("PODCAST_YAML")
	if podcastYAML == "" {
		return "podcast.yaml"
	}
	return podcastYAML
}

func feedURLFromPodcastYAML(path string) (string, error) {
	podcast, err := appu.LoadPodcastYAML(path)
	if err != nil {
		return "", cliErrorf("Error loading podcast YAML %s: %v", path, err)
	}
	if strings.TrimSpace(podcast.FeedURL) == "" {
		return "", cliErrorf("podcast YAML %s is missing feedURL", path)
	}
	return podcast.FeedURL, nil
}

func run(args []string) error {
	if len(args) != 2 {
		return cliErrorf("usage: feedupdater <episode YAML>")
	}
	YAMLFileName := args[1]
	feedFileName := "feed_podcast.xml"

	feedURL, err := feedURLFromPodcastYAML(podcastYAMLPath())
	if err != nil {
		return err
	}

	cfg, err := appu.LoadConfigYAML(YAMLFileName)
	if err != nil {
		return cliErrorf("Error loading config file: %v", err)
	}

	err = appu.DownloadFile(feedURL, feedFileName)
	if err != nil {
		return cliErrorf("Error downloading feed %s: %v", feedURL, err)
	}

	feed, err := appu.ReadXML(cfg, feedFileName)
	if err != nil {
		return cliErrorf("Error parsing feed: %v", err)
	}

	err = appu.UpsertEpisode(cfg, feed)
	if err != nil {
		return cliErrorf("Error updating feed episode: %v", err)
	}

	appu.WriteXML(feed)
	return nil
}
