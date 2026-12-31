package appu

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultW3CFeedValidatorURL = "https://validator.w3.org/feed/check.cgi"
	w3cFeedValidatorURLEnv     = "W3C_FEED_VALIDATOR_URL"
)

// W3CFeedResult is the parsed W3C Feed Validator outcome for one file.
type W3CFeedResult struct {
	Unreachable       bool
	UnreachableReason string
	Valid             bool
	ErrorCount        int
	WarningCount      int
	Errors            []string
	Warnings          []string
}

var w3cFeedHTTPClient = &http.Client{Timeout: 30 * time.Second}

// W3CFeedValidatorURL returns the validator endpoint. The default is the
// public W3C Feed Validator. W3C_FEED_VALIDATOR_URL overrides that
// default so tests can point at a local SOAP stub. Leave the override
// unset for production.
func W3CFeedValidatorURL() string {
	if override := strings.TrimSpace(os.Getenv(w3cFeedValidatorURLEnv)); override != "" {
		return override
	}
	return defaultW3CFeedValidatorURL
}

// CheckW3CFeed posts raw feed contents to the W3C Feed Validator and
// parses the SOAP 1.2 response. Transport failures, HTTP errors, and
// non-SOAP bodies, including the current W3C outage page, count as
// unreachable rather than as feed errors.
func CheckW3CFeed(contents []byte) W3CFeedResult {
	form := url.Values{}
	form.Set("output", "soap12")
	form.Set("manual", "1")
	form.Set("rawdata", string(contents))

	req, err := http.NewRequest(
		http.MethodPost,
		W3CFeedValidatorURL(),
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return unreachableW3C(fmt.Sprintf("W3C Feed Validator request failed: %v", err))
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := w3cFeedHTTPClient.Do(req)
	if err != nil {
		return unreachableW3C(fmt.Sprintf("W3C Feed Validator is unreachable: %v", err))
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return unreachableW3C(fmt.Sprintf("W3C Feed Validator response cannot be read: %v", err))
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return unreachableW3C(
			fmt.Sprintf("W3C Feed Validator returned HTTP %d", resp.StatusCode),
		)
	}

	result, err := parseW3CSOAP(body)
	if err != nil {
		return unreachableW3C(
			fmt.Sprintf("W3C Feed Validator returned a non-SOAP body: %v", err),
		)
	}
	return result
}

func unreachableW3C(reason string) W3CFeedResult {
	return W3CFeedResult{
		Unreachable:       true,
		UnreachableReason: reason,
	}
}

func parseW3CSOAP(body []byte) (W3CFeedResult, error) {
	decoder := xml.NewDecoder(bytes.NewReader(body))
	parsed := w3cSOAPParse{}
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return W3CFeedResult{}, err
		}
		if err := parsed.consume(decoder, token); err != nil {
			return W3CFeedResult{}, err
		}
	}
	return parsed.result()
}

type w3cSOAPParse struct {
	sawEnvelope bool
	sawResponse bool
	sawValidity bool
	validity    string
	errorCount  string
	warnCount   string
	errors      []string
	warnings    []string
	inError     bool
	inWarning   bool
}

func (p *w3cSOAPParse) consume(decoder *xml.Decoder, token xml.Token) error {
	switch value := token.(type) {
	case xml.StartElement:
		return p.start(decoder, value)
	case xml.EndElement:
		p.end(value)
	}
	return nil
}

func (p *w3cSOAPParse) start(decoder *xml.Decoder, start xml.StartElement) error {
	switch start.Name.Local {
	case "Envelope":
		p.sawEnvelope = true
	case "feedvalidationresponse":
		p.sawResponse = true
	case "error":
		p.inError = true
	case "warning":
		p.inWarning = true
	case "validity", "errorcount", "warningcount", "text":
		text, err := decodeElementText(decoder, start)
		if err != nil {
			return err
		}
		p.takeText(start.Name.Local, text)
	}
	return nil
}

func (p *w3cSOAPParse) takeText(name, text string) {
	switch name {
	case "validity":
		p.sawValidity = true
		p.validity = strings.TrimSpace(text)
	case "errorcount":
		p.errorCount = strings.TrimSpace(text)
	case "warningcount":
		p.warnCount = strings.TrimSpace(text)
	case "text":
		if p.inError {
			p.errors = append(p.errors, strings.TrimSpace(text))
		} else if p.inWarning {
			p.warnings = append(p.warnings, strings.TrimSpace(text))
		}
	}
}

func (p *w3cSOAPParse) end(end xml.EndElement) {
	switch end.Name.Local {
	case "error":
		p.inError = false
	case "warning":
		p.inWarning = false
	}
}

func (p *w3cSOAPParse) result() (W3CFeedResult, error) {
	if !p.sawEnvelope || !p.sawResponse || !p.sawValidity {
		return W3CFeedResult{}, fmt.Errorf("missing SOAP feedvalidationresponse")
	}
	errorCount, err := strconv.Atoi(p.errorCount)
	if err != nil {
		return W3CFeedResult{}, fmt.Errorf("invalid errorcount")
	}
	warningCount, err := strconv.Atoi(p.warnCount)
	if err != nil {
		return W3CFeedResult{}, fmt.Errorf("invalid warningcount")
	}

	valid := strings.EqualFold(p.validity, "true") && errorCount == 0
	result := W3CFeedResult{
		Valid:        valid,
		ErrorCount:   errorCount,
		WarningCount: warningCount,
		Errors:       p.errors,
		Warnings:     p.warnings,
	}
	if !valid && len(result.Errors) == 0 {
		result.Errors = []string{
			fmt.Sprintf(
				"W3C Feed Validator reported validity=%s errorcount=%d",
				p.validity,
				errorCount,
			),
		}
	}
	return result, nil
}

func decodeElementText(decoder *xml.Decoder, start xml.StartElement) (string, error) {
	var text string
	if err := decoder.DecodeElement(&text, &start); err != nil {
		return "", err
	}
	return text, nil
}
