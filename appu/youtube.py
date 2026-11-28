"""Create a cover-art video and upload it to YouTube."""

import json
import html
import logging
import os
import re
import shutil
import subprocess
import tempfile
import textwrap
import time
from pathlib import Path

import requests


YOUTUBE_UPLOAD_URL = "https://www.googleapis.com/upload/youtube/v3/videos"
YOUTUBE_THUMBNAIL_URL = "https://www.googleapis.com/upload/youtube/v3/thumbnails/set"
CHUNK_SIZE = 8 * 1024 * 1024
RETRIABLE_STATUS_CODES = (500, 502, 503, 504)
VALID_PRIVACY_STATUSES = ("private", "unlisted", "public")


def _token_path(cfg):
    return os.environ.get(
        "YOUTUBE_TOKEN_FILE",
        cfg.get(
            "youtube_token_file",
            str(Path.home() / ".config" / "appu" / "youtube-token.json"),
        ),
    )


def _refresh_access_token(cfg):
    token_path = _token_path(cfg)
    try:
        with open(token_path, "r", encoding="utf-8") as token_file:
            credentials = json.load(token_file)
    except (OSError, ValueError) as error:
        raise RuntimeError(
            "Unable to read YouTube OAuth token file: {}".format(token_path)
        ) from error

    required = ("refresh_token", "client_id", "client_secret", "token_uri")
    if any(not credentials.get(field) for field in required):
        raise RuntimeError("YouTube OAuth token file is missing required fields")

    try:
        response = requests.post(
            credentials["token_uri"],
            data={
                "client_id": credentials["client_id"],
                "client_secret": credentials["client_secret"],
                "refresh_token": credentials["refresh_token"],
                "grant_type": "refresh_token",
            },
            timeout=30,
        )
    except requests.RequestException as error:
        raise RuntimeError("Unable to refresh the YouTube OAuth token") from error

    if response.status_code != 200:
        raise RuntimeError(
            "YouTube OAuth token refresh failed (HTTP {})".format(
                response.status_code
            )
        )

    try:
        access_token = response.json().get("access_token")
    except ValueError as error:
        raise RuntimeError("Google returned an invalid OAuth token response") from error
    if not access_token:
        raise RuntimeError("Google returned no YouTube access token")
    return access_token


def _json_list(value, field_name):
    if not value:
        return []
    try:
        values = json.loads(value)
    except ValueError as error:
        raise ValueError("{} must be a JSON array".format(field_name)) from error
    if values is None:
        return []
    if not isinstance(values, list):
        raise ValueError("{} must be a JSON array".format(field_name))
    return [str(item).strip() for item in values if str(item).strip()]


def _unquote(value):
    value = value.strip()
    if len(value) > 1 and value[0] == value[-1] and value[0] in ("'", '"'):
        return value[1:-1]
    return value


def build_video_metadata(cfg):
    title = _unquote(cfg.get("title", ""))
    if not title:
        raise ValueError("The episode title is required for YouTube")
    if len(title) > 100:
        raise ValueError("YouTube video titles cannot exceed 100 characters")

    summary = _unquote(cfg.get("comment", ""))
    links = _json_list(cfg.get("youtube_links_json", "[]"), "youtube_links_json")
    description_parts = []
    if summary:
        description_parts.append(summary)
    if links:
        description_parts.append(
            "Enlaces mencionados:\n" + "\n".join("- " + link for link in links)
        )
    episode_url = cfg.get("youtube_episode_url", "").strip()
    if episode_url:
        description_parts.append("Escucha el episodio:\n" + episode_url)
    description = "\n\n".join(description_parts)
    if len(description) > 5000:
        raise ValueError("YouTube video descriptions cannot exceed 5000 characters")

    tags = _json_list(cfg.get("youtube_tags_json", "[]"), "youtube_tags_json")
    track = cfg.get("track", "").strip()
    if track:
        episode_tag = "episodio {}".format(track)
        if episode_tag not in tags:
            tags.append(episode_tag)

    privacy_status = cfg.get("youtube_privacy_status", "private").strip().lower()
    if privacy_status not in VALID_PRIVACY_STATUSES:
        raise ValueError(
            "youtube_privacy_status must be one of: {}".format(
                ", ".join(VALID_PRIVACY_STATUSES)
            )
        )

    language = cfg.get("youtube_language", "es").strip() or "es"
    made_for_kids = cfg.get("youtube_made_for_kids", "false").strip().lower() == "true"
    contains_synthetic_media = (
        cfg.get("youtube_contains_synthetic_media", "false").strip().lower() == "true"
    )
    has_paid_product_placement = (
        cfg.get("youtube_paid_product_placement", "false").strip().lower() == "true"
    )
    return {
        "snippet": {
            "title": title,
            "description": description,
            "tags": tags,
            "categoryId": cfg.get("youtube_category_id", "28").strip() or "28",
            "defaultLanguage": language,
            "defaultAudioLanguage": language,
        },
        "status": {
            "privacyStatus": privacy_status,
            "selfDeclaredMadeForKids": made_for_kids,
            "containsSyntheticMedia": contains_synthetic_media,
        },
        "paidProductPlacementDetails": {
            "hasPaidProductPlacement": has_paid_product_placement,
        },
    }


def _make_title_overlay(title, output_png):
    """Render the branded title card to PNG via librsvg or macOS sips."""
    lines = textwrap.wrap(title, width=21) or [title]
    title_svg = "\n".join(
        '<text x="955" y="{}" class="title">{}</text>'.format(
            400 + index * 88, html.escape(line)
        )
        for index, line in enumerate(lines[:4])
    )
    svg = '''<svg xmlns="http://www.w3.org/2000/svg" width="1920" height="1080">
      <defs>
        <linearGradient id="accent"><stop stop-color="#43e0c0"/><stop offset="1" stop-color="#61a9ff"/></linearGradient>
        <linearGradient id="background" x1="0" y1="0" x2="1" y2="1"><stop stop-color="#14263b"/><stop offset="1" stop-color="#07111f"/></linearGradient>
      </defs>
      <rect width="1920" height="1080" fill="url(#background)"/>
      <rect x="130" y="140" width="720" height="720" rx="36" fill="#ffffff" fill-opacity=".10" stroke="#ffffff" stroke-opacity=".72" stroke-width="4"/>
      <rect x="900" y="140" width="900" height="720" rx="36" fill="#081321" fill-opacity=".88" stroke="#ffffff" stroke-opacity=".12" stroke-width="2"/>
      <rect x="955" y="230" width="10" height="54" rx="5" fill="url(#accent)"/>
      <text x="995" y="270" fill="#a8f3e3" font-family="Arial,sans-serif" font-size="30" font-weight="700" letter-spacing="4">ENTRE DEV Y OPS</text>
      <g fill="#ffffff" font-family="Arial,sans-serif" font-size="64" font-weight="700">{title_svg}</g>
      <text x="955" y="765" fill="#b4c1d1" font-family="Arial,sans-serif" font-size="28">Podcast en español · Tecnología y cultura DevOps</text>
      <rect x="0" y="850" width="1920" height="230" fill="#050a12" fill-opacity=".96"/>
      <text x="120" y="920" fill="#9aaabd" font-family="Arial,sans-serif" font-size="24" font-weight="700" letter-spacing="4">ESCUCHANDO EL EPISODIO</text>
      <rect x="120" y="948" width="1680" height="3" fill="#253246"/>
    </svg>'''.format(title_svg=title_svg)
    svg_path = output_png + ".svg"
    with open(svg_path, "w", encoding="utf-8") as svg_file:
        svg_file.write(svg)
    try:
        if shutil.which("rsvg-convert"):
            command = ["rsvg-convert", "-o", output_png, svg_path]
        elif shutil.which("sips"):
            command = ["sips", "-s", "format", "png", svg_path, "--out", output_png]
        else:
            raise RuntimeError("Install librsvg (rsvg-convert) to render YouTube title cards")
        result = subprocess.run(command, stdout=subprocess.PIPE, stderr=subprocess.PIPE, check=False)
        if result.returncode != 0:
            message = result.stderr.decode("utf-8", "replace").strip()
            raise RuntimeError("Could not render YouTube title card: {}".format(message))
    finally:
        if os.path.exists(svg_path):
            os.unlink(svg_path)


def create_cover_video(audio_file, cover_file, title):
    if not os.path.isfile(audio_file):
        raise FileNotFoundError("Final podcast audio was not found: {}".format(audio_file))
    if not os.path.isfile(cover_file):
        raise FileNotFoundError("Podcast cover image was not found: {}".format(cover_file))

    handle, video_file = tempfile.mkstemp(prefix="appu-youtube-", suffix=".mp4")
    os.close(handle)
    overlay_file = video_file + ".png"
    background_file = video_file + ".background.png"
    _make_title_overlay(title, overlay_file)
    background_command = [
        "ffmpeg", "-hide_banner", "-loglevel", "error", "-y",
        "-f", "lavfi", "-i", "color=c=0x0b1525:s=1920x1080:r=1",
        "-i", cover_file, "-i", overlay_file,
        "-filter_complex",
        "[0:v]setsar=1[bg];"
        "[1:v]scale=680:680:force_original_aspect_ratio=increase,crop=680:680,setsar=1[art];"
        "[bg][2:v]overlay=0:0[layout];[layout][art]overlay=150:160,format=yuv420p[frame]",
        "-map", "[frame]", "-frames:v", "1", background_file,
    ]
    command = [
        "ffmpeg", "-hide_banner", "-loglevel", "error", "-y",
        "-loop", "1", "-framerate", "15", "-i", background_file,
        "-i", audio_file,
        "-filter_complex",
        "[1:a]asplit=2[aud][viz];"
        "[viz]volume=3,showwaves=s=1680x130:mode=p2p:scale=sqrt:draw=full:colors=0x00ffd5:r=15,"
        "format=rgba,dilation,dilation[wave];"
        "[0:v][wave]overlay=120:950:shortest=1,format=yuv420p[v]",
        "-map", "[v]", "-map", "[aud]",
        "-c:v", "libx264", "-preset", "ultrafast", "-tune", "stillimage",
        "-crf", "22", "-r", "15",
        "-c:a", "aac", "-b:a", "96k", "-shortest", "-movflags", "+faststart",
        video_file,
    ]
    try:
        result = subprocess.run(
            background_command,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            check=False,
        )
        if result.returncode != 0:
            message = result.stderr.decode("utf-8", "replace").strip()
            raise RuntimeError("ffmpeg could not compose the YouTube title card: {}".format(message))
        result = subprocess.run(
            command,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            check=False,
        )
    except OSError as error:
        os.unlink(video_file)
        for path in (overlay_file, background_file):
            if os.path.exists(path):
                os.unlink(path)
        raise RuntimeError("Unable to run ffmpeg to prepare the YouTube video") from error
    except RuntimeError:
        os.unlink(video_file)
        for path in (overlay_file, background_file):
            if os.path.exists(path):
                os.unlink(path)
        raise
    if result.returncode != 0:
        os.unlink(video_file)
        for path in (overlay_file, background_file):
            if os.path.exists(path):
                os.unlink(path)
        message = result.stderr.decode("utf-8", "replace").strip()
        raise RuntimeError("ffmpeg could not create the YouTube video: {}".format(message))
    for path in (overlay_file, background_file):
        if os.path.exists(path):
            os.unlink(path)
    return video_file


def _range_end(response):
    value = response.headers.get("Range", "")
    match = re.search(r"(\d+)-(\d+)$", value)
    return int(match.group(2)) if match else -1


def _query_upload_status(session, upload_url, access_token, total_size):
    response = session.put(
        upload_url,
        data=b"",
        headers={
            "Authorization": "Bearer " + access_token,
            "Content-Length": "0",
            "Content-Range": "bytes */{}".format(total_size),
        },
        timeout=(30, 120),
    )
    if response.status_code in (200, 201):
        return total_size, response.json()
    if response.status_code == 308:
        return _range_end(response) + 1, None
    if response.status_code in RETRIABLE_STATUS_CODES:
        return None, None
    raise RuntimeError(
        "YouTube upload status check failed (HTTP {})".format(response.status_code)
    )


def _resumable_upload(video_file, metadata, access_token):
    total_size = os.path.getsize(video_file)
    headers = {
        "Authorization": "Bearer " + access_token,
        "Content-Type": "application/json; charset=UTF-8",
        "X-Upload-Content-Type": "video/mp4",
        "X-Upload-Content-Length": str(total_size),
    }
    try:
        response = requests.post(
            YOUTUBE_UPLOAD_URL,
            params={
                "uploadType": "resumable",
                "part": "snippet,status,paidProductPlacementDetails",
            },
            headers=headers,
            json=metadata,
            timeout=30,
        )
    except requests.RequestException as error:
        raise RuntimeError("Unable to start the YouTube upload") from error
    if response.status_code not in (200, 201):
        raise RuntimeError(
            "YouTube rejected the upload request (HTTP {})".format(response.status_code)
        )
    upload_url = response.headers.get("Location")
    if not upload_url:
        raise RuntimeError("YouTube did not return a resumable upload URL")

    session = requests.Session()
    offset = 0
    with open(video_file, "rb") as source:
        while offset < total_size:
            source.seek(offset)
            chunk = source.read(min(CHUNK_SIZE, total_size - offset))
            end = offset + len(chunk) - 1
            chunk_headers = {
                "Authorization": "Bearer " + access_token,
                "Content-Type": "video/mp4",
                "Content-Length": str(len(chunk)),
                "Content-Range": "bytes {}-{}/{}".format(offset, end, total_size),
            }

            for attempt in range(5):
                try:
                    response = session.put(
                        upload_url,
                        data=chunk,
                        headers=chunk_headers,
                        timeout=(30, 300),
                    )
                except requests.RequestException:
                    response = None

                if response is not None and response.status_code in (200, 201):
                    return response.json()
                if response is not None and response.status_code == 308:
                    acknowledged = _range_end(response) + 1
                    if acknowledged <= offset:
                        if attempt < 4:
                            time.sleep(min(2 ** attempt, 16))
                            continue
                        raise RuntimeError("YouTube upload made no progress")
                    offset = acknowledged
                    break
                if response is not None and response.status_code not in RETRIABLE_STATUS_CODES:
                    raise RuntimeError(
                        "YouTube upload failed (HTTP {})".format(response.status_code)
                    )

                try:
                    acknowledged, completed = _query_upload_status(
                        session, upload_url, access_token, total_size
                    )
                except requests.RequestException:
                    acknowledged, completed = None, None
                if completed:
                    return completed
                if acknowledged is not None:
                    if acknowledged <= offset:
                        if attempt < 4:
                            time.sleep(min(2 ** attempt, 16))
                            continue
                        raise RuntimeError("YouTube upload made no progress")
                    offset = acknowledged
                    break
                time.sleep(min(2 ** attempt, 16))
            else:
                raise RuntimeError("YouTube upload failed after repeated retries")

    raise RuntimeError("YouTube upload ended without a video resource")


def _set_video_thumbnail(video_id, video_file, access_token):
    """Use a frame from the finished video as its custom thumbnail."""
    handle, thumbnail_file = tempfile.mkstemp(prefix="appu-youtube-thumb-", suffix=".jpg")
    os.close(handle)
    command = [
        "ffmpeg", "-hide_banner", "-loglevel", "error", "-y",
        "-ss", "2", "-i", video_file, "-frames:v", "1",
        "-vf", "scale=1920:1080:flags=lanczos", "-q:v", "2", thumbnail_file,
    ]
    try:
        result = subprocess.run(command, stdout=subprocess.PIPE, stderr=subprocess.PIPE, check=False)
        if result.returncode != 0:
            message = result.stderr.decode("utf-8", "replace").strip()
            raise RuntimeError("Could not extract a video thumbnail: {}".format(message))
        with open(thumbnail_file, "rb") as image_file:
            response = requests.post(
                YOUTUBE_THUMBNAIL_URL,
                params={"videoId": video_id},
                headers={
                    "Authorization": "Bearer " + access_token,
                    "Content-Type": "image/jpeg",
                },
                data=image_file,
                timeout=(30, 120),
            )
        if response.status_code not in (200, 201):
            raise RuntimeError(
                "YouTube rejected the custom thumbnail (HTTP {})".format(response.status_code)
            )
    finally:
        if os.path.exists(thumbnail_file):
            os.unlink(thumbnail_file)


def upload_episode(cfg, audio_file, cover_file):
    """Render and upload an episode video, then set a thumbnail from its frame."""
    metadata = build_video_metadata(cfg)
    video_file = create_cover_video(audio_file, cover_file, metadata["snippet"]["title"])
    try:
        access_token = _refresh_access_token(cfg)
        resource = _resumable_upload(video_file, metadata, access_token)
        video_id = resource.get("id")
        if video_id:
            try:
                _set_video_thumbnail(video_id, video_file, access_token)
            except (OSError, RuntimeError, requests.RequestException):
                logging.exception("Video uploaded, but setting its custom thumbnail failed")
    finally:
        if os.path.exists(video_file):
            os.unlink(video_file)

    if not video_id:
        raise RuntimeError("YouTube upload completed without returning a video ID")
    logging.info("Episode uploaded to YouTube: https://www.youtube.com/watch?v=%s", video_id)
    return video_id
