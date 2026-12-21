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

func run(args []string) error {
	feedURL := args[1]
	YAMLFileName := args[2]
	feedFileName := "feed_podcast.xml"

	cfg, err := appu.LoadConfigYAML(YAMLFileName)
	if err != nil {
		return fmt.Errorf("Error loading config file: %v", err)
	}

	err = appu.DownloadFile(feedURL, feedFileName)
	if err != nil {
		return fmt.Errorf("Error downloading feed %s: %v", feedURL, err)
	}

	feed, err := appu.ReadXML(cfg, feedFileName)
	if err != nil {
		return fmt.Errorf("Error parsing feed: %v", err)
	}

	err = appu.UpsertEpisode(cfg, feed)
	if err != nil {
		return fmt.Errorf("Error updating feed episode: %v", err)
	}

	appu.WriteXML(feed)
	return nil
}
