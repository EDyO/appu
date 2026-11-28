"""Upload one already-published podcast episode to YouTube."""

import argparse
from html.parser import HTMLParser
import json
import os
import tempfile
import xml.etree.ElementTree as ET
from urllib.parse import urljoin, urlparse

import requests

from youtube import build_video_metadata, upload_episode


DEFAULT_TAGS = ["Entre Dev y Ops", "podcast", "DevOps"]


class DescriptionParser(HTMLParser):
    """Convert RSS HTML descriptions to readable text and retain link targets."""

    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.parts = []
        self.links = []

    def handle_starttag(self, tag, attrs):
        if tag.lower() in ("br", "p", "div", "li"):
            self.parts.append("\n")
        if tag.lower() == "a":
            href = dict(attrs).get("href")
            if href:
                self.links.append(href.strip())

    def handle_endtag(self, tag):
        if tag.lower() in ("p", "div", "li"):
            self.parts.append("\n")

    def handle_data(self, data):
        self.parts.append(data)


class EpisodePageParser(HTMLParser):
    """Extract show notes and audio from the episode article."""

    VOID_TAGS = {
        "area", "base", "br", "col", "embed", "hr", "img", "input",
        "link", "meta", "param", "source", "track", "wbr",
    }

    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.in_content = False
        self.content_depth = 0
        self.audio_depth = 0
        self.parts = []
        self.audio_urls = []
        self.links = []
        self.current_link = None

    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        tag = tag.lower()
        classes = attrs.get("class", "").split()
        if not self.in_content:
            if "post-content" not in classes:
                return
            self.in_content = True
            self.content_depth = 1
        elif tag not in self.VOID_TAGS:
            self.content_depth += 1

        if tag == "audio":
            self.audio_depth += 1

        candidates = []
        if tag in ("audio", "source", "a"):
            candidates.extend((attrs.get("src"), attrs.get("href"), attrs.get("data-src")))
        if tag == "meta" and attrs.get("property", "").lower() in (
            "og:audio", "og:audio:url", "og:audio:secure_url"
        ):
            candidates.append(attrs.get("content"))
        for candidate in candidates:
            if candidate and _is_audio_url(candidate):
                self.audio_urls.append(candidate.strip())

        if tag == "a" and attrs.get("href") and not self.audio_depth:
            self.current_link = {"url": attrs["href"].strip(), "text": []}
        if tag in ("p", "div", "li", "br"):
            self.parts.append("\n")

    def handle_endtag(self, tag):
        if not self.in_content:
            return
        tag = tag.lower()
        if tag == "a" and self.current_link:
            label = " ".join("".join(self.current_link["text"]).split())
            self.links.append((label, self.current_link["url"]))
            self.current_link = None
        if tag == "audio":
            self.audio_depth = max(0, self.audio_depth - 1)
        if tag in ("p", "div", "li", "br"):
            self.parts.append("\n")
        if tag not in self.VOID_TAGS:
            self.content_depth -= 1
            if self.content_depth <= 0:
                self.in_content = False

    def handle_data(self, data):
        if self.in_content and not self.audio_depth:
            if self.current_link:
                self.current_link["text"].append(data)
            else:
                self.parts.append(data)


def _local_name(tag):
    return tag.rsplit("}", 1)[-1].lower()


def _is_audio_url(value):
    path = urlparse(value).path.lower()
    return path.endswith((".mp3", ".m4a", ".aac", ".ogg", ".wav"))


def _read_rss(source):
    if source.startswith(("http://", "https://")):
        response = requests.get(source, timeout=30)
        if response.status_code != 200:
            raise RuntimeError("RSS download failed (HTTP {})".format(response.status_code))
        return response.content
    with open(source, "rb") as rss_file:
        return rss_file.read()


def _child_text(element, name):
    for child in element:
        if _local_name(child.tag) == name:
            return "".join(child.itertext()).strip()
    return ""


def _episode_description(item):
    source = ""
    for name in ("description", "summary", "encoded"):
        source = _child_text(item, name)
        if source:
            break
    if not source:
        return ""

    parser = DescriptionParser()
    parser.feed(source)
    text = "".join(parser.parts)
    lines = [" ".join(line.split()) for line in text.splitlines()]
    description = "\n".join(line for line in lines if line)
    additional_links = [
        link for link in parser.links
        if link and link not in description
    ]
    if additional_links:
        link_list = "\n".join("- " + link for link in additional_links)
        if description:
            description += "\n\nEnlaces mencionados:\n" + link_list
        else:
            description = "Enlaces mencionados:\n" + link_list
    return description


def _episode_page_data(page_url):
    if not page_url.startswith(("http://", "https://")):
        return {}, ""
    response = requests.get(page_url, timeout=30)
    if response.status_code != 200:
        raise RuntimeError(
            "Episode page download failed (HTTP {})".format(response.status_code)
        )
    parser = EpisodePageParser()
    parser.feed(response.text)
    audio_urls = [urljoin(response.url, url) for url in parser.audio_urls]
    description = "".join(parser.parts)
    lines = [" ".join(line.split()) for line in description.splitlines()]
    description = "\n".join(line for line in lines if line)
    links = []
    for label, url in parser.links:
        full_url = urljoin(response.url, url)
        if full_url not in audio_urls and (label or full_url):
            links.append((label, full_url))
    if links:
        link_lines = [
            "- {}: {}".format(label, url) if label else "- " + url
            for label, url in links
        ]
        if "enlaces comentados" in description.lower():
            description += "\n" + "\n".join(link_lines)
        else:
            description += "\n\nEnlaces comentados:\n" + "\n".join(link_lines)
    return {
        "audio_urls": audio_urls,
        "description": description,
    }, response.url


def _find_episode(root, identifier, rss_source):
    channel = next(
        (element for element in root.iter() if _local_name(element.tag) == "channel"),
        root,
    )
    for item in channel:
        if _local_name(item.tag) != "item":
            continue
        guid = _child_text(item, "guid")
        episode_link = _child_text(item, "link")
        enclosure_url = ""
        for child in item:
            if _local_name(child.tag) == "enclosure":
                enclosure_url = child.attrib.get("url", "").strip()
                break
        if identifier in (guid, episode_link, enclosure_url):
            title = _child_text(item, "title")
            rss_description = _episode_description(item)
            if _is_audio_url(episode_link):
                page_data = {}
            else:
                page_data, _ = _episode_page_data(episode_link)
            if not enclosure_url and page_data.get("audio_urls"):
                enclosure_url = page_data["audio_urls"][0]
            if not title or not enclosure_url:
                raise ValueError("Selected RSS episode has no title or discoverable audio URL")
            description = page_data.get("description") or rss_description
            return {
                "title": title,
                "guid": guid,
                "episode_link": episode_link,
                "audio_url": enclosure_url,
                "description": description,
                "pub_date": _child_text(item, "pubdate"),
            }
    raise ValueError("No RSS episode matched the supplied GUID or enclosure URL")


def _download(url, destination):
    with requests.get(url, stream=True, timeout=(30, 120)) as response:
        if response.status_code != 200:
            raise RuntimeError(
                "Media download failed (HTTP {})".format(response.status_code)
            )
        with open(destination, "wb") as output:
            for chunk in response.iter_content(chunk_size=1024 * 1024):
                if chunk:
                    output.write(chunk)


def _parse_args():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--rss",
        required=True,
        help="RSS feed URL or local XML file",
    )
    parser.add_argument(
        "--episode",
        required=True,
        help="Exact RSS GUID or MP3 enclosure URL for one episode",
    )
    parser.add_argument(
        "--cover",
        required=True,
        help="Podcast-wide cover image path or URL from directFields.cover",
    )
    parser.add_argument(
        "--privacy-status",
        choices=("private", "unlisted", "public"),
        default="unlisted",
        help="Visibility for an upload (default: unlisted)",
    )
    parser.add_argument(
        "--category-id",
        default="28",
        help="YouTube video category ID (default: 28, Science & Technology)",
    )
    parser.add_argument(
        "--language",
        default="es",
        help="Video language (default: es)",
    )
    parser.add_argument(
        "--tag",
        action="append",
        dest="tags",
        help="Video tag; may be repeated",
    )
    parser.add_argument(
        "--token-file",
        help="OAuth token JSON path; defaults to YOUTUBE_TOKEN_FILE or Appu's config path",
    )
    parser.add_argument(
        "--upload",
        action="store_true",
        help="Actually upload the video; without this flag only show the selected metadata",
    )
    return parser.parse_args()


def main():
    args = _parse_args()
    root = ET.fromstring(_read_rss(args.rss))
    episode = _find_episode(root, args.episode, args.rss)
    description = episode["description"]
    if episode["pub_date"]:
        date_note = "Publicado originalmente: {}".format(episode["pub_date"])
        if date_note not in description:
            description = "{}\n\n{}".format(description, date_note).strip()

    cover_source = args.cover

    tags = args.tags if args.tags is not None else DEFAULT_TAGS
    cfg = {
        "title": episode["title"],
        "comment": description,
        "youtube_links_json": "[]",
        "youtube_episode_url": episode["audio_url"],
        "youtube_tags_json": json.dumps(tags, ensure_ascii=False),
        "youtube_privacy_status": args.privacy_status,
        "youtube_category_id": args.category_id,
        "youtube_language": args.language,
    }
    if args.token_file:
        os.environ["YOUTUBE_TOKEN_FILE"] = os.path.expanduser(args.token_file)
    metadata = build_video_metadata(cfg)

    print("Episode:", episode["title"])
    print("Original publication date:", episode["pub_date"] or "not present in RSS")
    print("MP3:", episode["audio_url"])
    print("Cover:", cover_source)
    print("Visibility:", args.privacy_status)
    print("Tags:", ", ".join(metadata["snippet"]["tags"]))
    print("Description:\n{}".format(metadata["snippet"]["description"]))
    if not args.upload:
        print("Dry run only. Add --upload to create and upload this video.")
        return

    with tempfile.TemporaryDirectory(prefix="appu-youtube-backfill-") as temp_dir:
        audio_path = os.path.join(temp_dir, "episode.mp3")
        cover_path = os.path.join(temp_dir, "cover")
        _download(episode["audio_url"], audio_path)
        if cover_source.startswith(("http://", "https://")):
            _download(cover_source, cover_path)
        else:
            cover_path = os.path.expanduser(cover_source)
        video_id = upload_episode(cfg, audio_path, cover_path)

    print("Uploaded:", "https://www.youtube.com/watch?v={}".format(video_id))


if __name__ == "__main__":
    main()
