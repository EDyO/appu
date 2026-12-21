package main

import (
	"fmt"
	"log"
	"os"

	"github.com/EDyO/appu/pkg/appu"
	"github.com/EDyO/appu/pkg/aws"
)

var (
	getSession         = aws.GetSession
	uploadFile         = aws.UploadFile
	createInvalidation = aws.CreateInvalidationRequest
)

func main() {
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
	uploadFileName := args[1]
	destinationKey := args[2]
	YAMLFileName := args[3]

	cfg, err := appu.LoadConfigYAML(YAMLFileName)
	if err != nil {
		return cliErrorf("Error loading config file: %v", err)
	}

	sess, err := getSession("eu-central-1")
	if err != nil {
		return err
	}

	if err = uploadFile(sess, uploadFileName, cfg.Bucket, destinationKey); err != nil {
		return err
	}

	pattern := fmt.Sprintf("/%s", destinationKey)
	if err := createInvalidation(sess, cfg.DistributionID, pattern); err != nil {
		return err
	}

	return nil
}
