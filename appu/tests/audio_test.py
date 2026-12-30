import os
import subprocess
from io import BytesIO

import pytest
from pydub import AudioSegment
from pydub.generators import Sine
from audio import (
    download_file,
    download_file_from_s3,
    load_audio,
    load_mp3,
    get_jingles,
    glue_tracks,
    normalize_audio,
    clamp_silence,
    add_tail_silence,
    UNSUPPORTED_AUDIO_FORMAT,
)


class MockAudioSegment(object):
    @classmethod
    def from_mp3(self, file_name):
        self._segment = list(range(50000))
        return self()

    def __len__(self):
        return len(self._segment)

    def __getitem__(self, val):
        return self._segment[val]

    def append(self, segment, crossfade=None):
        total = MockAudioSegment()
        total._segment.extend(segment._segment)
        return total


def mock_download_file(file_name, file_type='podcast'):
    return "files/{}.mp3".format(file_type)


def mock_get(url, headers={}):
    class MockResponse:
        def __init__(self):
            self.data = 'SOME CONTENT'
            self.headers = headers

        @property
        def content(self):
            return self.data.encode()

    return MockResponse()


def test_load_mp3(monkeypatch):
    original_name = 'original.mp3'
    monkeypatch.setattr(AudioSegment, 'from_mp3', MockAudioSegment.from_mp3)
    audio_segment = load_mp3(original_name)
    assert len(audio_segment) == 50000


def test_load_mp3_url(monkeypatch):
    original_name = 'https://service.com/original.mp3'
    monkeypatch.setattr(AudioSegment, 'from_mp3', MockAudioSegment.from_mp3)
    monkeypatch.setattr('audio.download_file', mock_download_file)
    audio_segment = load_mp3(original_name)
    assert len(audio_segment) == 50000


def test_load_unsupported_extension_fails():
    with pytest.raises(SystemExit) as sys_exit:
        load_audio('original.wav')
    assert UNSUPPORTED_AUDIO_FORMAT in str(sys_exit.value)


def test_download_file(monkeypatch, tmpdir):
    original_name = 'http://service.com/original.mp3'
    monkeypatch.setattr('requests.get', mock_get)
    downloaded_file = download_file(original_name, 'podcast')
    assert downloaded_file == 'files/podcast.mp3'
    downloaded_content = open(downloaded_file)
    assert downloaded_content.read() == 'SOME CONTENT'
    os.unlink('files/podcast.mp3')


def test_get_jingles(monkeypatch):
    song_name = 'song.mp3'
    monkeypatch.setattr(AudioSegment, 'from_mp3', MockAudioSegment.from_mp3)
    begin, end = get_jingles(song_name)
    assert len(begin) == 20000
    assert len(end) == 40000
    assert begin == list(range(20000))
    assert end == list(range(10000, 50000))


def test_glue_tracks(monkeypatch):
    first = MockAudioSegment.from_mp3("whatever")
    second = MockAudioSegment.from_mp3("Anything else")
    final = glue_tracks([(first, 0), (second, 1000)])
    assert len(final) == 100000


def test_clamp_silence_reduces_long_gaps():
    tone = Sine(440).to_audio_segment(duration=100)
    audio = tone + AudioSegment.silent(duration=1200) + tone
    result = clamp_silence(audio, max_silence_ms=500, silence_thresh=-40)
    assert abs(len(result) - 700) <= 1


def test_add_tail_silence_appends_duration():
    tone = Sine(440).to_audio_segment(duration=100)
    result = add_tail_silence(tone, duration_ms=4000)
    assert abs(len(result) - 4100) <= 1


def mp3_bytes(duration_ms=200, frequency=440):
    buffer = BytesIO()
    Sine(frequency).to_audio_segment(duration=duration_ms).export(
        buffer,
        format="mp3",
    )
    return buffer.getvalue()


def write_audio(path, duration_ms, frequency, fmt):
    path.parent.mkdir(parents=True, exist_ok=True)
    Sine(frequency).to_audio_segment(duration=duration_ms).export(
        str(path),
        format=fmt,
    )


def mp4_bytes(duration_ms=200, frequency=440):
    buffer = BytesIO()
    Sine(frequency).to_audio_segment(duration=duration_ms).export(
        buffer,
        format="mp4",
    )
    return buffer.getvalue()


def m4a_bytes(duration_ms=200, frequency=440):
    buffer = BytesIO()
    Sine(frequency).to_audio_segment(duration=duration_ms).export(
        buffer,
        format="ipod",
    )
    return buffer.getvalue()


def write_video_mp4(path, duration_s=0.4):
    path.parent.mkdir(parents=True, exist_ok=True)
    subprocess.run(
        [
            "ffmpeg",
            "-y",
            "-f",
            "lavfi",
            "-i",
            "sine=frequency=440:duration={}".format(duration_s),
            "-f",
            "lavfi",
            "-i",
            "color=c=black:s=32x32:d={}".format(duration_s),
            "-shortest",
            "-c:v",
            "mpeg4",
            "-c:a",
            "aac",
            str(path),
        ],
        check=True,
        capture_output=True,
    )


class MockS3Client(object):
    def __init__(self, payload):
        self.payload = payload
        self.calls = []

    def download_fileobj(self, bucket, object_name, data):
        self.calls.append((bucket, object_name))
        data.write(self.payload)


def test_download_file_from_s3(monkeypatch, tmp_path):
    payload = mp3_bytes()
    s3_client = MockS3Client(payload)
    monkeypatch.chdir(tmp_path)
    (tmp_path / "files").mkdir()

    downloaded = download_file_from_s3(
        "s3://episode-bucket/masters/episode.master.mp3",
        s3_client=s3_client,
    )

    assert downloaded == "files/episode.master.mp3"
    assert s3_client.calls == [
        ("episode-bucket", "masters/episode.master.mp3"),
    ]
    assert (tmp_path / downloaded).read_bytes() == payload


def test_download_file_from_s3_creates_default_client(monkeypatch, tmp_path):
    payload = mp3_bytes()
    s3_client = MockS3Client(payload)
    monkeypatch.chdir(tmp_path)
    (tmp_path / "files").mkdir()
    monkeypatch.setattr("audio.boto3.client", lambda service: s3_client)

    downloaded = download_file_from_s3("s3://episode-bucket/episode.mp3")

    assert downloaded == "files/episode.mp3"
    assert s3_client.calls == [("episode-bucket", "episode.mp3")]
    assert (tmp_path / downloaded).read_bytes() == payload


def test_load_mp3_s3_url(monkeypatch, tmp_path):
    payload = mp3_bytes(duration_ms=300)
    s3_client = MockS3Client(payload)
    monkeypatch.chdir(tmp_path)
    (tmp_path / "files").mkdir()
    monkeypatch.setattr("audio.boto3.client", lambda service: s3_client)

    audio_segment = load_mp3("s3://episode-bucket/masters/episode.master.mp3")

    assert len(audio_segment) > 0
    assert s3_client.calls == [
        ("episode-bucket", "masters/episode.master.mp3"),
    ]


def test_load_local_mp4(tmp_path):
    master = tmp_path / "episode.master.mp4"
    write_audio(master, 300, 440, "mp4")

    audio_segment = load_audio(str(master))

    assert len(audio_segment) > 0


def test_load_local_m4a(tmp_path):
    master = tmp_path / "episode.master.m4a"
    write_audio(master, 300, 440, "ipod")

    audio_segment = load_audio(str(master))

    assert len(audio_segment) > 0


def test_load_local_video_mp4_uses_audio_track(tmp_path):
    master = tmp_path / "recording.mp4"
    write_video_mp4(master)

    audio_segment = load_audio(str(master))

    assert len(audio_segment) > 0
    assert audio_segment.channels >= 1


def test_download_mp4_url_keeps_extension(monkeypatch, tmp_path):
    payload = mp4_bytes()
    monkeypatch.chdir(tmp_path)

    def mock_mp4_get(url, headers={}):
        class MockResponse:
            content = payload

        return MockResponse()

    monkeypatch.setattr("requests.get", mock_mp4_get)
    downloaded = download_file(
        "https://service.com/masters/episode.master.mp4",
        "podcast",
    )

    assert downloaded == "files/podcast.mp4"
    assert (tmp_path / downloaded).read_bytes() == payload


def test_load_https_mp4_keeps_extension_and_decodes(monkeypatch, tmp_path):
    payload = mp4_bytes(duration_ms=300)
    monkeypatch.chdir(tmp_path)

    def mock_mp4_get(url, headers={}):
        class MockResponse:
            content = payload

        return MockResponse()

    monkeypatch.setattr("requests.get", mock_mp4_get)
    audio_segment = load_audio(
        "https://service.com/masters/episode.master.mp4",
    )

    assert len(audio_segment) > 0
    assert (tmp_path / "files" / "podcast.mp4").is_file()
    assert not (tmp_path / "files" / "podcast.mp3").exists()


def test_load_s3_mp4_keeps_object_name(monkeypatch, tmp_path):
    payload = mp4_bytes(duration_ms=300)
    s3_client = MockS3Client(payload)
    monkeypatch.chdir(tmp_path)
    (tmp_path / "files").mkdir()
    monkeypatch.setattr("audio.boto3.client", lambda service: s3_client)

    audio_segment = load_audio(
        "s3://episode-bucket/masters/episode.master.mp4",
    )

    assert len(audio_segment) > 0
    assert s3_client.calls == [
        ("episode-bucket", "masters/episode.master.mp4"),
    ]
    assert (tmp_path / "files" / "episode.master.mp4").read_bytes() == payload


def test_get_jingles_from_mp4(tmp_path):
    song = tmp_path / "jingle.mp4"
    write_audio(song, 41000, 660, "mp4")

    begin, end = get_jingles(str(song))

    assert len(begin) == 20000
    assert len(end) == 40000


def test_normalize_audio_raises_quiet_tone():
    quiet = Sine(440).to_audio_segment(duration=200) - 20
    result = normalize_audio(quiet)

    assert len(result) == len(quiet)
    assert result.max_dBFS > quiet.max_dBFS
    assert result.max_dBFS <= 0


def test_clamp_silence_disabled_returns_original_audio():
    tone = Sine(440).to_audio_segment(duration=100)
    audio = tone + AudioSegment.silent(duration=1200) + tone

    result = clamp_silence(audio, max_silence_ms=0)

    assert result is audio


def test_clamp_silence_uses_default_threshold():
    tone = Sine(440).to_audio_segment(duration=100)
    audio = tone + AudioSegment.silent(duration=1500) + tone

    result = clamp_silence(audio)

    assert len(result) < len(audio)


def test_clamp_silence_leaves_short_audio_unchanged():
    tone = Sine(440).to_audio_segment(duration=400)

    result = clamp_silence(tone)

    assert result is tone


def test_add_tail_silence_disabled_returns_original_audio():
    tone = Sine(440).to_audio_segment(duration=100)

    result = add_tail_silence(tone, duration_ms=0)

    assert result is tone
