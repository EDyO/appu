package appu

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

const podcastEnclosureType = "audio/mpeg"

// rssDateLayouts are the RFC 822 date forms used by RSS 2.0 pubDate
// values, including the RFC1123Z form written by feedupdater.
var rssDateLayouts = []string{
	time.RFC1123Z,
	time.RFC1123,
	time.RFC822Z,
	time.RFC822,
	"Mon, 2 Jan 2006 15:04:05 -0700",
	"Mon, 2 Jan 2006 15:04:05 MST",
	"2 Jan 2006 15:04:05 -0700",
	"2 Jan 2006 15:04:05 MST",
}

type rssFeed struct {
	XMLName xml.Name    `xml:"rss"`
	Version string      `xml:"version,attr"`
	Channel *rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	Items       []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string         `xml:"title"`
	Description string         `xml:"description"`
	GUID        string         `xml:"guid"`
	PubDate     string         `xml:"pubDate"`
	Enclosures  []rssEnclosure `xml:"enclosure"`
}

type rssEnclosure struct {
	URL    string `xml:"url,attr"`
	Length string `xml:"length,attr"`
	Type   string `xml:"type,attr"`
}

// FeedValidation is the combined local and W3C result for one feed file.
type FeedValidation struct {
	LocalErrors          []string
	W3CUnreachable       bool
	W3CUnreachableReason string
	W3CErrors            []string
	W3CWarnings          []string
}

// Failed reports whether the combined result should stop a publish.
// Local errors and reachable W3C errors fail. A W3C outage after a local
// pass does not fail.
func (v FeedValidation) Failed() bool {
	if len(v.LocalErrors) > 0 {
		return true
	}
	if v.W3CUnreachable {
		return false
	}
	return len(v.W3CErrors) > 0
}

// LocalFeedErrors runs the offline RSS checks against path.
// The checks inspect the XML itself and do not treat a gofeed parse as
// proof that the feed is valid.
func LocalFeedErrors(path string) []string {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{fmt.Sprintf("feed file %s does not exist", path)}
		}
		return []string{fmt.Sprintf("feed file %s cannot be read: %v", path, err)}
	}
	if info.IsDir() {
		return []string{fmt.Sprintf("feed file %s is a directory", path)}
	}

	contents, err := os.ReadFile(path)
	if err != nil {
		return []string{fmt.Sprintf("feed file %s cannot be read: %v", path, err)}
	}

	feed, err := parseRSSFeed(contents)
	if err != nil {
		return []string{fmt.Sprintf("feed file %s is not well-formed XML: %v", path, err)}
	}
	if feed.XMLName.Local != "rss" {
		return []string{fmt.Sprintf("feed file %s is not an RSS document", path)}
	}

	errors := rssShapeErrors(feed)
	if len(errors) > 0 {
		return errors
	}
	return rssContentErrors(contents, feed)
}

func parseRSSFeed(contents []byte) (rssFeed, error) {
	decoder := xml.NewDecoder(bytes.NewReader(contents))
	var feed rssFeed
	seenRoot := false
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return rssFeed{}, err
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if !seenRoot {
			seenRoot = true
			feed.XMLName = start.Name
			feed.Version = xmlAttr(start, "version")
			continue
		}
		if feed.XMLName.Local != "rss" {
			if err := decoder.Skip(); err != nil {
				return rssFeed{}, err
			}
			continue
		}
		if isRSSElement(start.Name, "channel") && feed.Channel == nil {
			channel, err := readRSSChannel(decoder)
			if err != nil {
				return rssFeed{}, err
			}
			feed.Channel = &channel
			continue
		}
		if err := decoder.Skip(); err != nil {
			return rssFeed{}, err
		}
	}
	if !seenRoot {
		return rssFeed{}, fmt.Errorf("empty document")
	}
	return feed, nil
}

func readRSSChannel(decoder *xml.Decoder) (rssChannel, error) {
	var channel rssChannel
	for {
		token, err := decoder.Token()
		if err != nil {
			return rssChannel{}, err
		}
		switch value := token.(type) {
		case xml.StartElement:
			if err := readRSSChannelChild(decoder, value, &channel); err != nil {
				return rssChannel{}, err
			}
		case xml.EndElement:
			if isRSSElement(value.Name, "channel") {
				return channel, nil
			}
		}
	}
}

func readRSSChannelChild(decoder *xml.Decoder, start xml.StartElement, channel *rssChannel) error {
	switch {
	case isRSSElement(start.Name, "title") && strings.TrimSpace(channel.Title) == "":
		return decodeRSSText(decoder, start, &channel.Title)
	case isRSSElement(start.Name, "link") && strings.TrimSpace(channel.Link) == "":
		return decodeRSSText(decoder, start, &channel.Link)
	case isRSSElement(start.Name, "description") && strings.TrimSpace(channel.Description) == "":
		return decodeRSSText(decoder, start, &channel.Description)
	case isRSSElement(start.Name, "item"):
		item, err := readRSSItem(decoder)
		if err != nil {
			return err
		}
		channel.Items = append(channel.Items, item)
		return nil
	default:
		return decoder.Skip()
	}
}

func readRSSItem(decoder *xml.Decoder) (rssItem, error) {
	var item rssItem
	for {
		token, err := decoder.Token()
		if err != nil {
			return rssItem{}, err
		}
		switch value := token.(type) {
		case xml.StartElement:
			if err := readRSSItemChild(decoder, value, &item); err != nil {
				return rssItem{}, err
			}
		case xml.EndElement:
			if isRSSElement(value.Name, "item") {
				return item, nil
			}
		}
	}
}

func readRSSItemChild(decoder *xml.Decoder, start xml.StartElement, item *rssItem) error {
	switch {
	case isRSSElement(start.Name, "title") && strings.TrimSpace(item.Title) == "":
		return decodeRSSText(decoder, start, &item.Title)
	case isRSSElement(start.Name, "description") && strings.TrimSpace(item.Description) == "":
		return decodeRSSText(decoder, start, &item.Description)
	case isRSSElement(start.Name, "guid") && strings.TrimSpace(item.GUID) == "":
		return decodeRSSText(decoder, start, &item.GUID)
	case isRSSElement(start.Name, "pubDate") && strings.TrimSpace(item.PubDate) == "":
		return decodeRSSText(decoder, start, &item.PubDate)
	case isRSSElement(start.Name, "enclosure"):
		item.Enclosures = append(item.Enclosures, rssEnclosure{
			URL:    xmlAttr(start, "url"),
			Length: xmlAttr(start, "length"),
			Type:   xmlAttr(start, "type"),
		})
		return decoder.Skip()
	default:
		return decoder.Skip()
	}
}

func decodeRSSText(decoder *xml.Decoder, start xml.StartElement, dest *string) error {
	return decoder.DecodeElement(dest, &start)
}

func isRSSElement(name xml.Name, local string) bool {
	return name.Space == "" && name.Local == local
}

func xmlAttr(start xml.StartElement, local string) string {
	for _, attr := range start.Attr {
		if attr.Name.Space == "" && attr.Name.Local == local {
			return attr.Value
		}
	}
	return ""
}

func rssShapeErrors(feed rssFeed) []string {
	var errors []string
	if strings.TrimSpace(feed.Version) != "2.0" {
		errors = append(errors, "RSS version must be 2.0")
	}
	if feed.Channel == nil {
		errors = append(errors, "RSS feed is missing a channel")
	}
	return errors
}

func rssContentErrors(contents []byte, feed rssFeed) []string {
	var errors []string
	channel := feed.Channel
	if strings.TrimSpace(channel.Title) == "" {
		errors = append(errors, "channel is missing title")
	}
	if strings.TrimSpace(channel.Link) == "" {
		errors = append(errors, "channel is missing link")
	}
	if strings.TrimSpace(channel.Description) == "" {
		errors = append(errors, "channel is missing description")
	}

	errors = append(errors, itemErrors(channel.Items)...)
	errors = append(errors, pubDateErrors(contents)...)
	return errors
}

func itemErrors(items []rssItem) []string {
	var errors []string
	seen := map[string]int{}
	for i, item := range items {
		label := fmt.Sprintf("item %d", i+1)
		title := strings.TrimSpace(item.Title)
		description := strings.TrimSpace(item.Description)
		if title == "" && description == "" {
			errors = append(errors, label+" is missing both title and description")
		}
		guid := strings.TrimSpace(item.GUID)
		if guid == "" {
			errors = append(errors, label+" is missing a GUID")
		} else if first, exists := seen[guid]; exists {
			errors = append(
				errors,
				fmt.Sprintf("%s GUID %q duplicates item %d", label, guid, first),
			)
		} else {
			seen[guid] = i + 1
		}
		errors = append(errors, enclosureErrors(label, item.Enclosures)...)
	}
	return errors
}

func enclosureErrors(itemLabel string, enclosures []rssEnclosure) []string {
	var errors []string
	for i, enclosure := range enclosures {
		label := fmt.Sprintf("%s enclosure %d", itemLabel, i+1)
		if strings.TrimSpace(enclosure.URL) == "" {
			errors = append(errors, label+" is missing url")
		}
		if strings.TrimSpace(enclosure.Type) == "" {
			errors = append(errors, label+" is missing type")
		} else if enclosure.Type != podcastEnclosureType {
			errors = append(
				errors,
				fmt.Sprintf("%s type %q is not %s", label, enclosure.Type, podcastEnclosureType),
			)
		}
		if strings.TrimSpace(enclosure.Length) == "" {
			errors = append(errors, label+" is missing length")
			continue
		}
		if _, err := strconv.Atoi(enclosure.Length); err != nil {
			errors = append(
				errors,
				fmt.Sprintf("%s length %q is not an integer", label, enclosure.Length),
			)
		}
	}
	return errors
}

func pubDateErrors(contents []byte) []string {
	var errors []string
	decoder := xml.NewDecoder(strings.NewReader(string(contents)))
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "pubDate" {
			continue
		}
		var value string
		if err := decoder.DecodeElement(&value, &start); err != nil {
			errors = append(errors, "pubDate value cannot be read")
			continue
		}
		if !isRFC822Date(value) {
			errors = append(
				errors,
				fmt.Sprintf("pubDate %q is not an RFC 822 date", strings.TrimSpace(value)),
			)
		}
	}
	return errors
}

func isRFC822Date(value string) bool {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return false
	}
	for _, layout := range rssDateLayouts {
		if _, err := time.Parse(layout, trimmed); err == nil {
			return true
		}
	}
	return false
}

// ValidateFeedFile runs the local RSS checks and, after they pass, the
// W3C Feed Validator. Local failures skip the W3C request.
func ValidateFeedFile(path string) FeedValidation {
	result := FeedValidation{LocalErrors: LocalFeedErrors(path)}
	if len(result.LocalErrors) > 0 {
		return result
	}

	contents, err := os.ReadFile(path)
	if err != nil {
		result.LocalErrors = []string{
			fmt.Sprintf("feed file %s cannot be read: %v", path, err),
		}
		return result
	}

	w3c := CheckW3CFeed(contents)
	result.W3CUnreachable = w3c.Unreachable
	result.W3CUnreachableReason = w3c.UnreachableReason
	result.W3CErrors = w3c.Errors
	result.W3CWarnings = w3c.Warnings
	return result
}
