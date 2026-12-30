package aws

import (
	"os"
	"strings"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/session"
)

// awsEndpointURLEnv names the default-off override that points the AWS
// session at a custom endpoint, matching the Python publisher.
const awsEndpointURLEnv = "AWS_ENDPOINT_URL"

// GetSession obtains a new session object to use with AWS services.
// When AWS_ENDPOINT_URL is set, the session uses that endpoint so local
// stubs can stand in for S3 and CloudFront. When it is unset, GetSession
// keeps the current real AWS session.
func GetSession(region string) (*session.Session, error) {
	cfg := &aws.Config{Region: aws.String("eu-central-1")}
	if endpoint := os.Getenv(awsEndpointURLEnv); endpoint != "" {
		cfg.Endpoint = aws.String(endpoint)
		cfg.S3ForcePathStyle = aws.Bool(true)
		if strings.HasPrefix(endpoint, "http://") {
			cfg.DisableSSL = aws.Bool(true)
		}
	}

	session, err := session.NewSession(cfg)
	if err != nil {
		return nil, err
	}
	return session, nil
}
