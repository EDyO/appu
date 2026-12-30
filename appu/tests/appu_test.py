import base64
import json
import os
import subprocess
import sys
from pathlib import Path

from pydub.generators import Sine


APPU_DIR = Path(__file__).resolve().parents[1]
APPU_PY = APPU_DIR / "appu.py"
COVER_PNG = base64.b64decode(
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
)
TAGS = {
    "title": "Episode 127 - Publisher entrypoint",
    "artist": "Test Host",
    "album": "Appu Test Podcast",
    "track": "127",
    "comment": "Coverage fixture for the publisher entrypoint.",
}


def write_audio(path, duration_ms, frequency, fmt):
    path.parent.mkdir(parents=True, exist_ok=True)
    Sine(frequency).to_audio_segment(duration=duration_ms).export(
        str(path),
        format=fmt,
    )


def write_mp3(path, duration_ms, frequency):
    write_audio(path, duration_ms, frequency, "mp3")


def write_workspace(
    tmp_path,
    bucket="test-bucket",
    podcast_file="files/master.mp3",
    song_file="files/jingle.mp3",
    master_format="mp3",
    jingle_format="mp3",
):
    (tmp_path / "cfg").mkdir()
    (tmp_path / "files").mkdir()
    (tmp_path / "podcast").mkdir()
    if Path(podcast_file).name.startswith("missing"):
        write_mp3(tmp_path / "files" / "master.mp3", 2500, 440)
    else:
        write_audio(tmp_path / podcast_file, 2500, 440, master_format)
    # get_jingles() takes the last 40s of the song file, so the fixture
    # must be at least that long for the current publisher to load it.
    write_audio(tmp_path / song_file, 41000, 660, jingle_format)
    (tmp_path / "files" / "cover.png").write_bytes(COVER_PNG)
    (tmp_path / "cfg" / "config.cfg").write_text(
        "\n".join(
            [
                "[files-config]",
                "podcast_file = {}".format(podcast_file),
                "song_file = {}".format(song_file),
                "cover_file = files/cover.png",
                "final_file = podcast/episode.mp3",
                "podcast_bucket = {}".format(bucket),
                "",
                "[tag-config]",
                "title = {}".format(TAGS["title"]),
                "artist = {}".format(TAGS["artist"]),
                "album = {}".format(TAGS["album"]),
                "track = {}".format(TAGS["track"]),
                "year = 2026",
                "comment = {}".format(TAGS["comment"]),
                "",
            ]
        )
    )
    return tmp_path


def run_appu(workspace, *args):
    env = os.environ.copy()
    for key in (
        "AWS_ACCESS_KEY_ID",
        "AWS_SECRET_ACCESS_KEY",
        "AWS_SESSION_TOKEN",
        "AWS_PROFILE",
        "AWS_SHARED_CREDENTIALS_FILE",
    ):
        env.pop(key, None)
    return subprocess.run(
        [sys.executable, str(APPU_PY), *args],
        cwd=str(workspace),
        env=env,
        capture_output=True,
        text=True,
    )


def read_tags(mp3_path):
    result = subprocess.run(
        [
            "ffprobe",
            "-v",
            "error",
            "-show_entries",
            "format_tags=title,artist,album,track,comment",
            "-of",
            "json",
            str(mp3_path),
        ],
        capture_output=True,
        text=True,
        check=True,
    )
    tags = json.loads(result.stdout).get("format", {}).get("tags", {})
    return {key.lower(): value for key, value in tags.items()}


def test_no_upload_generates_tagged_episode(tmp_path):
    workspace = write_workspace(tmp_path)
    result = run_appu(workspace, "--no-upload")

    assert result.returncode == 0, result.stderr
    final_file = workspace / "podcast" / "episode.mp3"
    assert final_file.is_file()
    assert final_file.stat().st_size > 0
    assert read_tags(final_file) == TAGS


def test_no_upload_skips_upload(tmp_path):
    workspace = write_workspace(tmp_path, bucket="test-bucket")
    result = run_appu(workspace, "--no-upload", "-debug")

    assert result.returncode == 0, result.stderr
    assert "Skipping upload" in result.stderr
    assert (workspace / "podcast" / "episode.mp3").is_file()


def test_empty_bucket_skips_upload(tmp_path):
    workspace = write_workspace(tmp_path, bucket="")
    result = run_appu(workspace, "-debug")

    assert result.returncode == 0, result.stderr
    assert "Skipping upload" in result.stderr
    assert (workspace / "podcast" / "episode.mp3").is_file()


def test_missing_config_fails_without_output(tmp_path):
    result = run_appu(tmp_path, "--no-upload")

    assert result.returncode != 0
    assert not (tmp_path / "podcast" / "episode.mp3").exists()


def test_missing_audio_fails_without_output(tmp_path):
    workspace = write_workspace(
        tmp_path,
        podcast_file="files/missing.mp3",
    )
    result = run_appu(workspace, "--no-upload")

    assert result.returncode != 0
    assert not (workspace / "podcast" / "episode.mp3").exists()


def test_no_upload_from_mp4_master_writes_tagged_mp3(tmp_path):
    workspace = write_workspace(
        tmp_path,
        podcast_file="files/master.mp4",
        song_file="files/jingle.mp4",
        master_format="mp4",
        jingle_format="mp4",
    )
    result = run_appu(workspace, "--no-upload")

    assert result.returncode == 0, result.stderr
    final_file = workspace / "podcast" / "episode.mp3"
    assert final_file.is_file()
    assert final_file.stat().st_size > 0
    assert read_tags(final_file) == TAGS
    probe = subprocess.run(
        [
            "ffprobe",
            "-v",
            "error",
            "-show_entries",
            "format=format_name",
            "-of",
            "json",
            str(final_file),
        ],
        capture_output=True,
        text=True,
        check=True,
    )
    assert "mp3" in probe.stdout


def test_unsupported_master_fails_without_output(tmp_path):
    workspace = write_workspace(tmp_path)
    wav_path = workspace / "files" / "master.wav"
    write_audio(wav_path, 2500, 440, "wav")
    config_path = workspace / "cfg" / "config.cfg"
    config_path.write_text(
        config_path.read_text().replace(
            "podcast_file = files/master.mp3",
            "podcast_file = files/master.wav",
        )
    )
    result = run_appu(workspace, "--no-upload")

    assert result.returncode != 0
    assert "Accepted extensions: .mp3, .mp4, .m4a" in (
        result.stderr + result.stdout
    )
    assert not (workspace / "podcast" / "episode.mp3").exists()
