import logging
import sys

from cli import get_logger, parse_config


CONFIG_TEXT = """[files-config]
podcast_file = files/original_record.mp3
song_file = files/song.mp3
cover_file = files/logo.png
final_file = podcast/episode.mp3
podcast_bucket = test-bucket

[tag-config]
title = Episode title
artist = Author
album = Author's podcast
track = 1
year = 2018
comment = "Notes about this episode"
"""

EXPECTED_CONFIG = {
    "podcast_file": "files/original_record.mp3",
    "song_file": "files/song.mp3",
    "cover_file": "files/logo.png",
    "final_file": "podcast/episode.mp3",
    "podcast_bucket": "test-bucket",
    "title": "Episode title",
    "artist": "Author",
    "album": "Author's podcast",
    "track": "1",
    "year": "2018",
    "comment": '"Notes about this episode"',
}


def write_config(path, text=CONFIG_TEXT):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text)


def test_get_logger():
    logger = get_logger()
    assert isinstance(logger, logging.Logger)
    handlerClasses = []
    for handler in logger.handlers:
        handlerClasses.append(handler.__class__)
    assert logging.StreamHandler in handlerClasses
    assert logger.level == logging.WARNING


def test_get_logger_debug(monkeypatch):
    testargs = ["appu", "-debug"]
    monkeypatch.setattr(sys, "argv", testargs)
    logger = get_logger()
    assert logger.level == logging.DEBUG


def test_parse_config_reads_cfg_config_file(monkeypatch, tmp_path):
    write_config(tmp_path / "cfg" / "config.cfg")
    monkeypatch.chdir(tmp_path)

    cfg = parse_config()

    assert cfg == EXPECTED_CONFIG


def test_parse_config_missing_file_returns_empty_dict(monkeypatch, tmp_path):
    monkeypatch.chdir(tmp_path)

    cfg = parse_config()

    assert cfg == {}


def test_parse_config_ignores_other_documented_locations(monkeypatch, tmp_path):
    write_config(tmp_path / "config.cfg")
    write_config(tmp_path / "appu" / "config.cfg")
    monkeypatch.chdir(tmp_path)

    cfg = parse_config()

    assert cfg == {}
