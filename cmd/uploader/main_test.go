package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EDyO/appu/pkg/appu"
	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/session"
	"gopkg.in/yaml.v2"
)

func TestUploaderMissingArguments(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected uploader to panic when required arguments are missing")
		}
	}()

	_ = run([]string{"uploader"})
}

func TestUploaderConfigLoadFailure(t *testing.T) {
	err := run([]string{
		"uploader",
		"new_feed.xml",
		"feed.xml",
		filepath.Join(t.TempDir(), "missing.yaml"),
	})
	if err == nil {
		t.Fatal("expected uploader to fail when the episode YAML cannot be loaded")
	}
	if !strings.Contains(err.Error(), "Error loading config file:") {
		t.Errorf("error = %q, want config load failure", err)
	}
}

func TestUploaderSuccessUsesCurrentUploadAndInvalidationFields(t *testing.T) {
	t.Chdir(t.TempDir())

	cfg := appu.Config{
		Bucket:         "mypodcast-episodes",
		DistributionID: "EDIST123",
	}
	configYAML, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal episode YAML: %v", err)
	}
	if err := os.WriteFile("episode.yaml", configYAML, 0o644); err != nil {
		t.Fatalf("write episode YAML: %v", err)
	}
	if err := os.WriteFile("new_feed.xml", []byte("<rss></rss>"), 0o644); err != nil {
		t.Fatalf("write feed file: %v", err)
	}

	originalGetSession := getSession
	originalUploadFile := uploadFile
	originalCreateInvalidation := createInvalidation
	var gotRegion, gotUploadFile, gotBucket, gotKey, gotDistribution, gotPattern string
	getSession = func(region string) (*session.Session, error) {
		gotRegion = region
		return session.NewSession(&aws.Config{Region: aws.String("eu-central-1")})
	}
	uploadFile = func(_ *session.Session, uploadFileDir, bucket, destinationKey string) error {
		gotUploadFile = uploadFileDir
		gotBucket = bucket
		gotKey = destinationKey
		return nil
	}
	createInvalidation = func(_ *session.Session, distribution, pattern string) error {
		gotDistribution = distribution
		gotPattern = pattern
		return nil
	}
	t.Cleanup(func() {
		getSession = originalGetSession
		uploadFile = originalUploadFile
		createInvalidation = originalCreateInvalidation
	})

	if err := run([]string{"uploader", "new_feed.xml", "feed.xml", "episode.yaml"}); err != nil {
		t.Fatalf("uploader success path: %v", err)
	}

	if gotRegion != "eu-central-1" {
		t.Errorf("session region = %q, want eu-central-1", gotRegion)
	}
	if gotUploadFile != "new_feed.xml" {
		t.Errorf("upload file = %q, want new_feed.xml", gotUploadFile)
	}
	if gotBucket != "mypodcast-episodes" {
		t.Errorf("bucket = %q, want mypodcast-episodes", gotBucket)
	}
	if gotKey != "feed.xml" {
		t.Errorf("destination key = %q, want feed.xml", gotKey)
	}
	if gotDistribution != "EDIST123" {
		t.Errorf("distribution = %q, want EDIST123", gotDistribution)
	}
	if gotPattern != "/feed.xml" {
		t.Errorf("invalidation path = %q, want /feed.xml", gotPattern)
	}
}
