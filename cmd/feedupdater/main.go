package main

import (
	"fmt"
	"log"
	"os"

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

func run(args []string) error {
	feedURL := args[1]
	YAMLFileName := args[2]
	feedFileName := "feed_podcast.xml"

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
