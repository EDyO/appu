#!/usr/bin/env python3
"""Run the documented publish sequence against local fixtures.

The job builds the four Go commands and the documented Docker image,
serves local HTTP, AWS, and W3C stubs, then runs epidator, the
documented Docker publisher, feedupdater, feedvalidator, and uploader
in that order. Overrides from the earlier child issues keep Drive, S3,
CloudFront, the public W3C Feed Validator, and the public network out
of the run.
"""

from __future__ import annotations

import base64
import json
import os
import shutil
import socket
import ssl
import subprocess
import sys
import tempfile
import threading
from datetime import datetime
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, unquote, urlparse


IMAGE = "ghcr.io/edyo/appu:local"
TRACK = "mypodcast-1"
MASTER_NAME = "{}.master.mp3".format(TRACK)
EPISODE_YAML = "{}.yaml".format(TRACK)
EPISODE_MP3 = "{}.mp3".format(TRACK)
BUCKET = "mypodcast-episodes"
DISTRIBUTION_ID = "EDIST123"
FEED_KEY = "feed.xml"
EPISODE_KEY = "podcast/{}".format(EPISODE_MP3)
COVER_PNG = base64.b64decode(
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
)
DOCKER_HOST = "host.docker.internal"
CONTAINER_CA = "/home/appu/files/local-ca.pem"


class FixtureHTTPServer:
    """Local HTTP or HTTPS fixture server."""

    def __init__(self, certfile=None, keyfile=None):
        self.routes = {}
        self.certfile = certfile
        self.keyfile = keyfile
        self._server = None
        self._thread = None

    def start(self):
        fixtures = self

        class Handler(BaseHTTPRequestHandler):
            def log_message(self, format, *args):
                return

            def _payload(self):
                path = unquote(urlparse(self.path).path)
                return fixtures.routes.get(path)

            def do_HEAD(self):
                body = self._payload()
                if body is None:
                    self.send_response(404)
                    self.end_headers()
                    return
                self.send_response(200)
                self.send_header("Content-Type", "application/octet-stream")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()

            def do_GET(self):
                body = self._payload()
                if body is None:
                    self.send_response(404)
                    self.end_headers()
                    return
                self.send_response(200)
                self.send_header("Content-Type", "application/octet-stream")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

        self._server = ThreadingHTTPServer(("0.0.0.0", 0), Handler)
        if self.certfile and self.keyfile:
            context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
            context.load_cert_chain(self.certfile, self.keyfile)
            self._server.socket = context.wrap_socket(
                self._server.socket,
                server_side=True,
            )
        self._thread = threading.Thread(target=self._server.serve_forever, daemon=True)
        self._thread.start()
        return self._server.server_address[1]

    def stop(self):
        if self._server is not None:
            self._server.shutdown()
            self._server.server_close()
        if self._thread is not None:
            self._thread.join(timeout=5)


class LocalAWSStub:
    """Path-style S3 stub plus CloudFront CreateInvalidation."""

    def __init__(self, persist_dir=None):
        self.objects = {}
        self.invalidations = []
        self.unexpected = []
        self.persist_dir = Path(persist_dir) if persist_dir is not None else None
        self._lock = threading.Lock()
        self._server = None
        self._thread = None
        if self.persist_dir is not None:
            self.persist_dir.mkdir(parents=True, exist_ok=True)
            self._write_persist_state()

    def _write_persist_state(self):
        if self.persist_dir is None:
            return
        objects_dir = self.persist_dir / "objects"
        objects_dir.mkdir(parents=True, exist_ok=True)
        index = []
        for (bucket, key), stored in sorted(self.objects.items()):
            object_dir = objects_dir / bucket
            object_path = object_dir / key
            object_path.parent.mkdir(parents=True, exist_ok=True)
            object_path.write_bytes(stored["body"])
            meta_path = Path(str(object_path) + ".meta.json")
            meta_path.write_text(
                json.dumps({"content_type": stored["content_type"]}) + "\n"
            )
            index.append({"bucket": bucket, "key": key})
        (self.persist_dir / "index.json").write_text(
            json.dumps({"objects": index}) + "\n"
        )
        (self.persist_dir / "invalidations.json").write_text(
            json.dumps(self.invalidations) + "\n"
        )
        (self.persist_dir / "unexpected.json").write_text(
            json.dumps(self.unexpected) + "\n"
        )

    def start(self):
        stub = self

        class Handler(BaseHTTPRequestHandler):
            def log_message(self, format, *args):
                return

            def _read_body(self):
                length = int(self.headers.get("Content-Length") or 0)
                return self.rfile.read(length) if length else b""

            def _object_id(self):
                path = unquote(urlparse(self.path).path).lstrip("/")
                bucket, _, key = path.partition("/")
                return bucket, key

            def do_PUT(self):
                bucket, key = self._object_id()
                body = self._read_body()
                if not bucket or not key:
                    self.send_response(400)
                    self.end_headers()
                    return
                with stub._lock:
                    stub.objects[(bucket, key)] = {
                        "body": body,
                        "content_type": self.headers.get("Content-Type", ""),
                    }
                    stub._write_persist_state()
                self.send_response(200)
                self.send_header("ETag", '"local-stub"')
                self.end_headers()

            def do_HEAD(self):
                bucket, key = self._object_id()
                with stub._lock:
                    stored = stub.objects.get((bucket, key))
                if stored is None:
                    self.send_response(404)
                    self.end_headers()
                    return
                self.send_response(200)
                self.send_header("Content-Type", stored["content_type"])
                self.send_header("Content-Length", str(len(stored["body"])))
                self.send_header("ETag", '"local-stub"')
                self.end_headers()

            def do_GET(self):
                bucket, key = self._object_id()
                with stub._lock:
                    stored = stub.objects.get((bucket, key))
                if stored is None:
                    self.send_response(404)
                    self.end_headers()
                    return
                body = stored["body"]
                self.send_response(200)
                self.send_header("Content-Type", stored["content_type"])
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

            def do_POST(self):
                path = unquote(urlparse(self.path).path)
                body = self._read_body()
                if "/invalidation" not in path:
                    with stub._lock:
                        stub.unexpected.append("POST {}".format(path))
                        stub._write_persist_state()
                    self.send_response(400)
                    self.end_headers()
                    return
                with stub._lock:
                    stub.invalidations.append({"path": path, "body": body.decode("utf-8")})
                    stub._write_persist_state()
                self.send_response(201)
                self.send_header("Content-Type", "text/xml")
                self.end_headers()
                self.wfile.write(
                    b"""<?xml version="1.0"?>
<Invalidation>
  <Id>ISTUB</Id>
  <Status>InProgress</Status>
  <CreateTime>2026-12-21T05:26:27.000Z</CreateTime>
  <InvalidationBatch>
    <Paths>
      <Quantity>1</Quantity>
      <Items><Path>/feed.xml</Path></Items>
    </Paths>
    <CallerReference>appu-stub</CallerReference>
  </InvalidationBatch>
</Invalidation>"""
                )

        self._server = ThreadingHTTPServer(("0.0.0.0", 0), Handler)
        self._thread = threading.Thread(target=self._server.serve_forever, daemon=True)
        self._thread.start()
        return self._server.server_address[1]

    def stop(self):
        if self._server is not None:
            self._server.shutdown()
            self._server.server_close()
        if self._thread is not None:
            self._thread.join(timeout=5)


class LocalW3CStub:
    """SOAP stub for the W3C Feed Validator rawdata POST."""

    VALID_SOAP = """<?xml version="1.0" encoding="UTF-8"?>
<env:Envelope xmlns:env="http://www.w3.org/2003/05/soap-envelope">
<env:Body>
<m:feedvalidationresponse xmlns:m="http://www.w3.org/2005/10/feed-validator">
  <m:validity>true</m:validity>
  <m:errors>
    <m:errorcount>0</m:errorcount>
    <m:errorlist></m:errorlist>
  </m:errors>
  <m:warnings>
    <m:warningcount>0</m:warningcount>
    <m:warninglist></m:warninglist>
  </m:warnings>
</m:feedvalidationresponse>
</env:Body>
</env:Envelope>
"""

    def __init__(self, persist_dir=None):
        self.requests = []
        self.persist_dir = Path(persist_dir) if persist_dir is not None else None
        self._lock = threading.Lock()
        self._server = None
        self._thread = None
        if self.persist_dir is not None:
            self.persist_dir.mkdir(parents=True, exist_ok=True)
            self._write_persist_state()

    def _write_persist_state(self):
        if self.persist_dir is None:
            return
        (self.persist_dir / "requests.json").write_text(
            json.dumps(self.requests) + "\n"
        )

    def start(self):
        stub = self

        class Handler(BaseHTTPRequestHandler):
            def log_message(self, format, *args):
                return

            def do_POST(self):
                length = int(self.headers.get("Content-Length") or 0)
                body = self.rfile.read(length) if length else b""
                parsed = parse_qs(body.decode("utf-8"), keep_blank_values=True)
                record = {
                    "path": unquote(urlparse(self.path).path),
                    "output": (parsed.get("output") or [""])[0],
                    "manual": (parsed.get("manual") or [""])[0],
                    "rawdata": (parsed.get("rawdata") or [""])[0],
                }
                with stub._lock:
                    stub.requests.append(record)
                    stub._write_persist_state()
                payload = stub.VALID_SOAP.encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "application/soap+xml; charset=utf-8")
                self.send_header("Content-Length", str(len(payload)))
                self.end_headers()
                self.wfile.write(payload)

        self._server = ThreadingHTTPServer(("0.0.0.0", 0), Handler)
        self._thread = threading.Thread(target=self._server.serve_forever, daemon=True)
        self._thread.start()
        return self._server.server_address[1]

    def stop(self):
        if self._server is not None:
            self._server.shutdown()
            self._server.server_close()
        if self._thread is not None:
            self._thread.join(timeout=5)


def repo_root():
    return Path(__file__).resolve().parents[1]


def fail(message):
    raise SystemExit(message)


def run(command, cwd=None, env=None, stdout_path=None):
    stdout = None
    if stdout_path is not None:
        stdout = open(stdout_path, "wb")
    try:
        result = subprocess.run(
            command,
            cwd=cwd,
            env=env,
            stdout=stdout if stdout is not None else subprocess.PIPE,
            stderr=subprocess.PIPE,
        )
    finally:
        if stdout is not None:
            stdout.close()
    stdout_text = ""
    if stdout_path is None and result.stdout:
        stdout_text = result.stdout.decode("utf-8", "replace")
    stderr_text = result.stderr.decode("utf-8", "replace") if result.stderr else ""
    if result.returncode != 0:
        sys.stderr.write(stdout_text)
        sys.stderr.write(stderr_text)
        fail("command failed ({}): {}".format(result.returncode, " ".join(command)))
    return stdout_text, stderr_text


def require_tool(name):
    if shutil.which(name) is None:
        fail("{} is required to run the documented publish sequence".format(name))


def require_docker():
    require_tool("docker")
    probe = subprocess.run(["docker", "info"], capture_output=True, text=True)
    if probe.returncode != 0:
        sys.stderr.write(probe.stderr)
        fail("docker daemon is not available")


def resolved_addresses(name):
    try:
        infos = socket.getaddrinfo(name, None)
    except socket.gaierror:
        return []
    addresses = []
    for info in infos:
        address = info[4][0]
        if address not in addresses:
            addresses.append(address)
    return addresses


def docker_host_is_local():
    for address in resolved_addresses(DOCKER_HOST):
        if address.startswith("127.") or address == "::1" or address.startswith("172.17."):
            return True
    return False


def map_docker_host_to_loopback():
    line = "127.0.0.1 {}\n".format(DOCKER_HOST)
    try:
        with open("/etc/hosts", "a", encoding="utf-8") as hosts:
            hosts.write(line)
        return
    except OSError:
        pass
    subprocess.run(
        ["sudo", "tee", "-a", "/etc/hosts"],
        input=line,
        text=True,
        check=False,
        stdout=subprocess.DEVNULL,
    )


def ensure_docker_host():
    if docker_host_is_local():
        return
    map_docker_host_to_loopback()
    if not docker_host_is_local():
        fail(
            "{} must resolve to the local runner so the documented Docker "
            "publisher can reach the local fixtures".format(DOCKER_HOST)
        )


def isolated_env(extra=None):
    env = {}
    skip = {
        "PODCAST_YAML",
        "SCRIPT_HTML",
        "DRIVE_CREDENTIALS_FILE",
        "AWS_ENDPOINT_URL",
        "W3C_FEED_VALIDATOR_URL",
        "AWS_ACCESS_KEY_ID",
        "AWS_SECRET_ACCESS_KEY",
        "AWS_SESSION_TOKEN",
        "AWS_PROFILE",
        "AWS_SHARED_CREDENTIALS_FILE",
        "AWS_CONFIG_FILE",
        "HTTP_PROXY",
        "HTTPS_PROXY",
        "http_proxy",
        "https_proxy",
        "NO_PROXY",
        "no_proxy",
    }
    for key, value in os.environ.items():
        if key not in skip:
            env[key] = value
    env.update(
        {
            "AWS_ACCESS_KEY_ID": "testing",
            "AWS_SECRET_ACCESS_KEY": "testing",
            "AWS_EC2_METADATA_DISABLED": "true",
            "AWS_DEFAULT_REGION": "eu-central-1",
            "AWS_REGION": "eu-central-1",
            "HTTP_PROXY": "http://127.0.0.1:1",
            "HTTPS_PROXY": "http://127.0.0.1:1",
            "http_proxy": "http://127.0.0.1:1",
            "https_proxy": "http://127.0.0.1:1",
            "NO_PROXY": "127.0.0.1,localhost,{}".format(DOCKER_HOST),
            "no_proxy": "127.0.0.1,localhost,{}".format(DOCKER_HOST),
        }
    )
    if extra:
        env.update(extra)
    return env


def write_credentials(path):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(
        "\n".join(
            [
                "[default]",
                "aws_access_key_id = testing",
                "aws_secret_access_key = testing",
                "",
            ]
        )
    )
    path.chmod(0o644)


def write_local_tls_cert(certfile, keyfile):
    run(
        [
            "openssl",
            "req",
            "-x509",
            "-newkey",
            "rsa:2048",
            "-sha256",
            "-days",
            "1",
            "-nodes",
            "-keyout",
            str(keyfile),
            "-out",
            str(certfile),
            "-subj",
            "/CN={}".format(DOCKER_HOST),
            "-addext",
            "subjectAltName=DNS:{},DNS:localhost,IP:127.0.0.1".format(DOCKER_HOST),
        ]
    )


def write_podcast_yaml(path, http_base, https_base):
    sample = (repo_root() / "podcast.yaml.sample").read_text()
    replacements = {
        "http://my.podcast.com/podcast/feed.xml": "{}/podcast/feed.xml".format(http_base),
        "https://my.podcast.com/masters/<FILE>": "{}/masters/<FILE>".format(https_base),
        "https://my.podcast.com/podcast": "{}/podcast".format(http_base),
        "https://my.podcast.com/media/intro.mp3": "{}/media/intro.mp3".format(https_base),
        "https://my.podcast.com/media/cover.png": "{}/media/cover.png".format(http_base),
        "distributionID: XXXXXXXXX": "distributionID: {}".format(DISTRIBUTION_ID),
    }
    contents = sample
    for old, new in replacements.items():
        if old not in contents:
            fail("podcast.yaml.sample is missing {}".format(old))
        contents = contents.replace(old, new, 1)
    path.write_text(contents)


def generate_mp3(output_dir, filename, frequency, duration):
    run(
        [
            "docker",
            "run",
            "--rm",
            "--user",
            "{}:{}".format(os.getuid(), os.getgid()),
            "--entrypoint",
            "ffmpeg",
            "-v",
            "{}:/out".format(output_dir),
            IMAGE,
            "-y",
            "-f",
            "lavfi",
            "-i",
            "sine=frequency={}:duration={}".format(frequency, duration),
            "-ac",
            "1",
            "/out/{}".format(filename),
        ]
    )
    generated = Path(output_dir) / filename
    if not generated.is_file() or generated.stat().st_size <= 0:
        fail("failed to generate {}".format(generated))
    return generated.read_bytes()


def build_commands(workspace):
    root = repo_root()
    for command in ("epidator", "feedupdater", "feedvalidator", "uploader"):
        print("Building ./{}".format(command))
        run(
            ["go", "build", "-o", str(workspace / command), "./cmd/{}".format(command)],
            cwd=str(root),
        )


def build_image():
    print("Building {}".format(IMAGE))
    run(
        ["docker", "build", "-t", IMAGE, "appu/."],
        cwd=str(repo_root()),
    )


def documented_docker_run(workspace, credentials, endpoint, aws_profile=None):
    # Keep the documented mounts and image command. Extra flags only point
    # the container at the local stubs, matching the #150 publisher test.
    # REQUESTS_CA_BUNDLE trusts the local HTTPS audio fixtures; the
    # publisher downloads https URLs and treats plain http as a local path.
    # Pass AWS_PROFILE only when the caller set it, matching the Action and
    # the documented docker run. Sequence fixtures keep [default] and leave
    # AWS_PROFILE unset.
    command = [
        "docker",
        "run",
        "--rm",
        "--add-host={}:host-gateway".format(DOCKER_HOST),
        "-e",
        "AWS_ENDPOINT_URL={}".format(endpoint),
        "-e",
        "AWS_DEFAULT_REGION=eu-central-1",
        "-e",
        "AWS_EC2_METADATA_DISABLED=true",
        "-e",
        "REQUESTS_CA_BUNDLE={}".format(CONTAINER_CA),
        "-v",
        "{}/data/cfg:/home/appu/cfg".format(workspace),
        "-v",
        "{}:/home/appu/.aws/credentials".format(credentials),
    ]
    if aws_profile:
        command.extend(["-e", "AWS_PROFILE={}".format(aws_profile)])
    command.extend(
        [
            "-v",
            "{}/data/files:/home/appu/files".format(workspace),
            "-v",
            "{}/data/podcast:/home/appu/podcast".format(workspace),
            IMAGE,
        ]
    )
    return command


def assert_contains(text, needle, label):
    if needle not in text:
        fail("{} is missing {!r}:\n{}".format(label, needle, text))


def assert_episode_yaml(workspace, http_base, https_base):
    path = workspace / EPISODE_YAML
    if not path.is_file():
        fail("epidator did not write {}".format(path))
    text = path.read_text()
    for needle in (
        "title: Podcast 1 - My Podcast",
        "summary: In this episode I'll talk about my podcast.",
        "album: My Podcast",
        "artist: Me",
        "bucket: {}".format(BUCKET),
        "cover: {}/media/cover.png".format(http_base),
        "distributionID: {}".format(DISTRIBUTION_ID),
        "episodeURL: {}/podcast/{}".format(http_base, EPISODE_MP3),
        "intro: {}/media/intro.mp3".format(https_base),
        "master: {}/masters/{}".format(https_base, MASTER_NAME),
        "trackNo: 2",
    ):
        assert_contains(text, needle, "episode YAML")


def assert_generated_config(workspace, https_base):
    path = workspace / "data" / "cfg" / "config.cfg"
    if not path.is_file():
        fail("epidator did not write {}".format(path))
    text = path.read_text()
    year = datetime.now().strftime("%Y")
    for needle in (
        "podcast_file   = {}/masters/{}".format(https_base, MASTER_NAME),
        "song_file      = {}/media/intro.mp3".format(https_base),
        "cover_file     = files/cover.png",
        "final_file     = podcast/{}".format(EPISODE_MP3),
        "podcast_bucket = {}".format(BUCKET),
        "title   = Podcast 1 - My Podcast",
        "artist  = Me",
        "album   = My Podcast",
        "track   = 2",
        "year    = {}".format(year),
        "comment = In this episode I'll talk about my podcast.",
    ):
        assert_contains(text, needle, "config.cfg")
    cover = workspace / "data" / "files" / "cover.png"
    if not cover.is_file() or cover.read_bytes() != COVER_PNG:
        fail("epidator did not download the local cover fixture")


def prepare_publisher_volumes(workspace):
    for relative in (
        "data",
        "data/cfg",
        "data/files",
        "data/podcast",
        "data/aws",
    ):
        path = workspace / relative
        if not path.is_dir():
            fail("epidator did not create {}".format(path))
        path.chmod(0o777)


def assert_edited_mp3(workspace, stub):
    output = workspace / "data" / "podcast" / EPISODE_MP3
    if not output.is_file() or output.stat().st_size <= 0:
        fail("edited MP3 was not written to {}".format(output))
    stored = stub.objects.get((BUCKET, EPISODE_KEY))
    if stored is None:
        fail(
            "stub did not receive s3://{}/{}; objects={}".format(
                BUCKET, EPISODE_KEY, sorted(stub.objects)
            )
        )
    if stored["content_type"] != "audio/mpeg":
        fail(
            "uploaded Content-Type = {!r}, want audio/mpeg".format(
                stored["content_type"]
            )
        )
    if stored["body"] != output.read_bytes():
        fail("uploaded object bytes do not match the edited MP3")
    return output.read_bytes()


def assert_updated_feed(workspace, episode_url, episode_length, fixture_feed):
    new_feed_path = workspace / "new_feed.xml"
    if not new_feed_path.is_file() or new_feed_path.stat().st_size <= 0:
        fail("feedupdater did not write new_feed.xml")
    new_feed = new_feed_path.read_text()
    for needle in (
        "Podcast 1 - My Podcast",
        episode_url,
        "Earlier episode",
        'length="{}"'.format(episode_length),
    ):
        assert_contains(new_feed, needle, "new_feed.xml")
    downloaded = workspace / "feed_podcast.xml"
    if not downloaded.is_file():
        fail("feedupdater did not write feed_podcast.xml")
    if downloaded.read_bytes() != fixture_feed:
        fail("feed_podcast.xml does not match the downloaded local feed fixture")
    if "Podcast 1 - My Podcast" in downloaded.read_text():
        fail("feed_podcast.xml should keep the downloaded feed, not the updated episode")


def assert_w3c_stub(stub, new_feed):
    if not stub.requests:
        fail("feedvalidator did not call the local W3C stub")
    request = stub.requests[0]
    if request.get("output") != "soap12":
        fail("W3C stub output = {!r}, want soap12".format(request.get("output")))
    if request.get("manual") != "1":
        fail("W3C stub manual = {!r}, want 1".format(request.get("manual")))
    if request.get("rawdata") != new_feed:
        fail("W3C stub rawdata does not match new_feed.xml")


def assert_uploaded_feed(workspace, stub):
    new_feed = (workspace / "new_feed.xml").read_bytes()
    stored = stub.objects.get((BUCKET, FEED_KEY))
    if stored is None:
        fail(
            "stub did not receive s3://{}/{}; objects={}".format(
                BUCKET, FEED_KEY, sorted(stub.objects)
            )
        )
    if stored["body"] != new_feed:
        fail("uploaded feed bytes do not match new_feed.xml")
    if stub.unexpected:
        fail("unexpected AWS stub requests: {}".format(stub.unexpected))
    if not stub.invalidations:
        fail("uploader did not request a CloudFront invalidation")
    invalidation = stub.invalidations[0]
    want_path = "/2020-05-31/distribution/{}/invalidation".format(DISTRIBUTION_ID)
    if invalidation["path"] != want_path:
        fail(
            "CloudFront path = {!r}, want {}".format(invalidation["path"], want_path)
        )
    if "<Path>/feed.xml</Path>" not in invalidation["body"]:
        fail("invalidation body does not contain path /feed.xml:\n{}".format(
            invalidation["body"]
        ))


def main():
    require_tool("go")
    require_tool("openssl")
    require_docker()
    ensure_docker_host()

    root = repo_root()
    feed_bytes = (root / "test_data" / "local-feed.xml").read_bytes()
    script_html = root / "test_data" / "episode-script.html"

    fixtures = FixtureHTTPServer()
    aws_stub = LocalAWSStub()
    w3c_stub = LocalW3CStub()
    http_port = fixtures.start()
    aws_port = aws_stub.start()
    w3c_port = w3c_stub.start()
    host_http = "http://{}:{}".format(DOCKER_HOST, http_port)
    host_aws = "http://{}:{}".format(DOCKER_HOST, aws_port)
    local_aws = "http://127.0.0.1:{}".format(aws_port)
    local_w3c = "http://127.0.0.1:{}".format(w3c_port)
    audio_fixtures = None

    try:
        with tempfile.TemporaryDirectory(prefix="appu-publish-sequence-") as tmp:
            workspace = Path(tmp)
            audio_dir = workspace / "audio"
            audio_dir.mkdir()
            home = workspace / "home"
            credentials = home / ".aws" / "credentials"
            write_credentials(credentials)
            certfile = workspace / "local-ca.pem"
            keyfile = workspace / "local-ca.key"
            write_local_tls_cert(certfile, keyfile)
            audio_fixtures = FixtureHTTPServer(certfile=str(certfile), keyfile=str(keyfile))
            https_port = audio_fixtures.start()
            host_https = "https://{}:{}".format(DOCKER_HOST, https_port)

            build_commands(workspace)
            build_image()

            print("Generating local master and jingle fixtures")
            master_bytes = generate_mp3(audio_dir, MASTER_NAME, 440, 3)
            intro_bytes = generate_mp3(audio_dir, "intro.mp3", 660, 41)
            fixtures.routes.update(
                {
                    "/podcast/feed.xml": feed_bytes,
                    "/media/cover.png": COVER_PNG,
                }
            )
            audio_fixtures.routes.update(
                {
                    "/masters/{}".format(MASTER_NAME): master_bytes,
                    "/media/intro.mp3": intro_bytes,
                }
            )

            write_podcast_yaml(workspace / "podcast.yaml", host_http, host_https)
            epidator_env = isolated_env(
                {
                    "HOME": str(home),
                    "PODCAST_YAML": str(workspace / "podcast.yaml"),
                    "SCRIPT_HTML": str(script_html),
                }
            )

            print("Running documented epidator command")
            stdout, stderr = run(
                ["./epidator", MASTER_NAME],
                cwd=str(workspace),
                env=epidator_env,
            )
            if stdout:
                print(stdout, end="")
            if stderr:
                print(stderr, end="")
            assert_episode_yaml(workspace, host_http, host_https)
            assert_generated_config(workspace, host_https)
            prepare_publisher_volumes(workspace)
            ca_dest = workspace / "data" / "files" / "local-ca.pem"
            ca_dest.write_bytes(certfile.read_bytes())
            ca_dest.chmod(0o644)

            print("Running documented Docker publisher against {}".format(host_aws))
            docker_env = isolated_env({"HOME": str(home), "PWD": str(workspace)})
            stdout, stderr = run(
                documented_docker_run(
                    workspace,
                    credentials,
                    host_aws,
                    aws_profile=docker_env.get("AWS_PROFILE"),
                ),
                cwd=str(workspace),
                env=docker_env,
            )
            if stdout:
                print(stdout, end="")
            if stderr:
                print(stderr, end="")
            edited = assert_edited_mp3(workspace, aws_stub)
            fixtures.routes["/podcast/{}".format(EPISODE_MP3)] = edited

            print("Running documented feedupdater command")
            stdout, stderr = run(
                ["./feedupdater", EPISODE_YAML],
                cwd=str(workspace),
                env=epidator_env,
                stdout_path=str(workspace / "new_feed.xml"),
            )
            if stderr:
                print(stderr, end="")
            episode_url = "{}/podcast/{}".format(host_http, EPISODE_MP3)
            assert_updated_feed(workspace, episode_url, len(edited), feed_bytes)

            print("Running documented feedvalidator command")
            validator_env = isolated_env(
                {
                    "HOME": str(home),
                    "W3C_FEED_VALIDATOR_URL": local_w3c,
                }
            )
            stdout, stderr = run(
                ["./feedvalidator", "new_feed.xml"],
                cwd=str(workspace),
                env=validator_env,
            )
            if stdout:
                print(stdout, end="")
            if stderr:
                print(stderr, end="")
            assert_w3c_stub(w3c_stub, (workspace / "new_feed.xml").read_text())

            print("Running documented uploader command")
            uploader_env = isolated_env(
                {
                    "HOME": str(home),
                    "AWS_ENDPOINT_URL": local_aws,
                }
            )
            stdout, stderr = run(
                ["./uploader", "new_feed.xml", FEED_KEY, EPISODE_YAML],
                cwd=str(workspace),
                env=uploader_env,
            )
            if stdout:
                print(stdout, end="")
            if stderr:
                print(stderr, end="")
            assert_uploaded_feed(workspace, aws_stub)
    finally:
        fixtures.stop()
        if audio_fixtures is not None:
            audio_fixtures.stop()
        aws_stub.stop()
        w3c_stub.stop()

    print(
        "documented publish sequence completed with local fixtures: "
        "episode YAML, config.cfg, edited MP3, uploaded objects, and updated feed"
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
