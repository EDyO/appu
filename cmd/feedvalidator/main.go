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
	if len(args) != 2 {
		return cliErrorf("usage: feedvalidator <feed XML>")
	}

	result := appu.ValidateFeedFile(args[1])
	printFeedValidation(result)
	if result.Failed() {
		return cliErrorf("feed validation failed")
	}
	return nil
}

func printFeedValidation(result appu.FeedValidation) {
	for _, message := range result.LocalErrors {
		fmt.Fprintln(os.Stderr, message)
	}
	if len(result.LocalErrors) > 0 {
		return
	}
	if result.W3CUnreachable {
		fmt.Fprintf(
			os.Stderr,
			"W3C Feed Validator could not be reached: %s\n",
			result.W3CUnreachableReason,
		)
		fmt.Fprintln(os.Stderr, "continuing with the local validation result")
		return
	}
	for _, message := range result.W3CErrors {
		fmt.Fprintf(os.Stderr, "W3C Feed Validator error: %s\n", message)
	}
	for _, message := range result.W3CWarnings {
		fmt.Fprintf(os.Stderr, "W3C Feed Validator warning: %s\n", message)
	}
}
