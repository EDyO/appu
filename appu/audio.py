import re
import logging
import os
from urllib.parse import unquote, urlparse
import requests
import boto3
from botocore.exceptions import ClientError
from pydub import AudioSegment
from pydub.effects import normalize, compress_dynamic_range
from pydub.silence import detect_silence

ACCEPTED_AUDIO_EXTENSIONS = ('.mp3', '.mp4', '.m4a')
UNSUPPORTED_AUDIO_FORMAT = (
    'Incorrect audio file format. Accepted extensions: .mp3, .mp4, .m4a'
)


def audio_extension(file_name):
    """Return the lowercase extension of a local path or remote URL."""
    parsed = urlparse(file_name)
    path = unquote(parsed.path if parsed.scheme else file_name)
    return os.path.splitext(path)[1].lower()


def require_accepted_audio_extension(file_name):
    """Return the accepted extension or stop before decoding."""
    extension = audio_extension(file_name)
    if extension not in ACCEPTED_AUDIO_EXTENSIONS:
        raise SystemExit(UNSUPPORTED_AUDIO_FORMAT)
    return extension


def download_file(audio_file_name, file_type):
    """
    Download a remote audio URL into the files directory,
    keeping the source extension in the local filename.
    """
    remotefile = requests.get(
        audio_file_name,
        headers={"User-Agent": "Wget/1.19.4 (linux-gnu)"})
    # Set different file name if is jingle or podcast file.
    result_file = "files/{}{}".format(
        file_type,
        require_accepted_audio_extension(audio_file_name),
    )
    os.makedirs(os.path.dirname(result_file), exist_ok=True)
    with open(result_file, 'wb') as output:
        output.write(remotefile.content)
    return result_file


def download_file_from_s3(s3_url, s3_client=None):
    """Download a file from an S3 bucket

    Arguments:
    s3_url (string): URL
    s3_client (boto3.session.Session.client): S3 client to use. If not
      specified one is created. This is only useful for testing.

    Returns:
    string: File downloaded
    """

    # If no S3 client was specified, create a new one.
    if s3_client is None:
        s3_client = boto3.client('s3')

    url_parts = s3_url.split("/")
    bucket, object_parts = url_parts[2], url_parts[3:]
    object_name = "/".join(object_parts)
    file_name = "files/{}".format(object_parts[-1])

    # Download the file, catching possible errors.
    with open(file_name, 'wb') as data:
        s3_client.download_fileobj(bucket, object_name, data)

    return file_name


def load_audio(audio_file_name, file_type='podcast'):
    """
    Load audio from a local path, HTTPS URL, or S3 URL.

    Masters and jingles may be MP3, MP4, or M4A. MP4 files with a video
    track are decoded from their audio track. The published episode is
    still exported as MP3 by the publisher entrypoint.
    """
    url_pattern = re.compile('^http[s]://')
    s3_pattern = re.compile('^s3://')
    require_accepted_audio_extension(audio_file_name)
    if url_pattern.match(audio_file_name):
        audio_file_name = download_file(audio_file_name, file_type)
    elif s3_pattern.match(audio_file_name):
        audio_file_name = download_file_from_s3(audio_file_name)
    extension = require_accepted_audio_extension(audio_file_name)
    if extension == '.mp3':
        return AudioSegment.from_mp3(audio_file_name)
    return AudioSegment.from_file(audio_file_name)


def load_mp3(mp3_file_name, file_type='podcast'):
    """Load audio, keeping the historical MP3 loader name."""
    return load_audio(mp3_file_name, file_type)


def get_jingles(song_file_name):
    """
    This function returns both starting and ending
    jingles.
    """
    song = load_audio(song_file_name, "jingle")
    return song[:20000], song[-40000:]


def glue_tracks(tracks):
    """
    This functions glues all tracks in a single one,
    using the specified fade for each track, and
    returns the resulting audio.
    """
    final = tracks[0][0]
    for audio, fade in tracks[1:]:
        final = final.append(audio, crossfade=fade)
    return final

def normalize_audio(podcast_file):
    """
    This function normalize track
    """
    # Normalize with a bit more headroom and apply gentle compression
    normalized = normalize(podcast_file, headroom=-3.0)
    return compress_dynamic_range(
        normalized,
        threshold=-18.0,   # start compressing just under loud speech peaks
        ratio=3.0,
        attack=5.0,
        release=120.0,
    )


def clamp_silence(audio, max_silence_ms=900, edge_keep_ms=200, crossfade_ms=30, silence_thresh=None):
    """
    Limit stretches of silence to a maximum duration.
    Any silent region longer than max_silence_ms is trimmed to that length,
    preserving a small portion of the original edges and crossfading
    the inserted silent chunk to avoid hard cuts.
    """
    if max_silence_ms <= 0:
        return audio

    if silence_thresh is None:
        # Be less sensitive to low-volume speech; treat only very quiet parts as silence.
        silence_thresh = max(audio.dBFS - 25, -65)

    edge_keep_ms = min(edge_keep_ms, max_silence_ms // 2)

    silent_ranges = detect_silence(
        audio,
        min_silence_len=max_silence_ms + 200,
        silence_thresh=silence_thresh,
    )

    if not silent_ranges:
        return audio

    output = AudioSegment.empty()
    cursor = 0
    for start, end in silent_ranges:
        # preserve edges but keep total replaced silence equal to max_silence_ms
        lead_keep = min(edge_keep_ms, max_silence_ms // 2, end - start)
        trail_keep = min(edge_keep_ms, max_silence_ms - lead_keep, end - start - lead_keep)
        middle_silence = max(max_silence_ms - lead_keep - trail_keep, 0)

        lead_seg = audio[cursor:start + lead_keep]
        trail_seg = audio[end - trail_keep:end]

        fade_amt = min(crossfade_ms, len(lead_seg) // 2, len(trail_seg) // 2)
        if fade_amt > 0:
            lead_seg = lead_seg.fade_out(fade_amt)
            trail_seg = trail_seg.fade_in(fade_amt)

        output += lead_seg
        output += AudioSegment.silent(duration=middle_silence)
        output += trail_seg
        cursor = end

    output += audio[cursor:]
    return output


def add_tail_silence(audio, duration_ms=4000):
    """Append silence at the end of the track."""
    if duration_ms <= 0:
        return audio
    return audio + AudioSegment.silent(duration=duration_ms)
