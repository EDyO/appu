package main

import (
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/EDyO/appu/pkg/appu"
	"gopkg.in/yaml.v2"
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

func cliErrorf(format string, err error) error {
	return cliMessage(fmt.Sprintf(format, err))
}

func run(args []string) error {
	trackName := args[1]
	if err := validateMasterTrackName(trackName); err != nil {
		return err
	}
	podcastYAML := os.Getenv("PODCAST_YAML")
	if podcastYAML == "" {
		podcastYAML = "podcast.yaml"
	}

	details, err := appu.GetEpisodeDetails(
		trackName,
		podcastYAML,
	)
	if err != nil {
		return err
	}

	outputData, err := yaml.Marshal(details)
	if err != nil {
		return err
	}

	filename := fmt.Sprintf(
		"%s.yaml",
		strings.Split(trackName, ".")[0],
	)
	err = os.WriteFile(filename, outputData, 0644)
	if err != nil {
		return cliErrorf("Error writing yaml file: %v", err)
	}

	cfg, err := appu.LoadConfigYAML(filename)
	if err != nil {
		return cliErrorf("Error loading config file: %v", err)
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}

	volumes := map[string]string{
		fmt.Sprintf("%s/data/aws", cwd):     "/home/appu/.aws",
		fmt.Sprintf("%s/data/cfg", cwd):     "/home/appu/cfg",
		fmt.Sprintf("%s/data/files", cwd):   "/home/appu/files",
		fmt.Sprintf("%s/data/podcast", cwd): "/home/appu/podcast",
	}

	if err := os.Mkdir(fmt.Sprintf("%s/data", cwd), 0755); err != nil {
		return err
	}
	for directory := range volumes {
		if err := os.Mkdir(directory, 0755); err != nil {
			return err
		}
	}

	err = cfg.PrepareFiles()
	if err != nil {
		return cliErrorf("Config error: %v", err)
	}

	return nil
}

func validateMasterTrackName(trackName string) error {
	lower := strings.ToLower(trackName)
	for _, extension := range []string{".mp3", ".mp4", ".m4a"} {
		if strings.HasSuffix(lower, extension) {
			return nil
		}
	}
	return fmt.Errorf(
		"unsupported master file extension; accepted extensions: .mp3, .mp4, .m4a",
	)
}
