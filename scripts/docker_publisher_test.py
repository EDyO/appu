#!/usr/bin/env python3
"""Run the documented Docker publisher against a local S3 stub.

This test builds appu/. with the documented Dockerfile, prepares the
documented data volumes, and runs the documented docker run mounts.
AWS_ENDPOINT_URL points boto3 at an in-process stub so the upload never
leaves the machine.
"""

from __future__ import annotations

import base64
import os
import shutil
import subprocess
import sys
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import unquote, urlparse


IMAGE = "ghcr.io/edyo/appu:local"
BUCKET = "local-appu-episodes"
FINAL_FILE = "podcast/mypodcast-1.mp3"
COVER_PNG = base64.b64decode(
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
)


class LocalS3Stub:
    """Minimal path-style S3 stub for boto3 upload_file."""

    def __init__(self):
        self.objects = {}
        self._server = None
        self._thread = None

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
                stub.objects[(bucket, key)] = {
                    "body": body,
                    "content_type": self.headers.get("Content-Type", ""),
                }
                self.send_response(200)
                self.send_header("ETag", '"local-stub"')
                self.end_headers()

            def do_HEAD(self):
                bucket, key = self._object_id()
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


def run(command, cwd=None, env=None):
    result = subprocess.run(
        command,
        cwd=cwd,
        env=env,
        capture_output=True,
        text=True,
    )
    if result.returncode != 0:
        sys.stderr.write(result.stdout)
        sys.stderr.write(result.stderr)
        raise SystemExit(
            "command failed ({}): {}".format(result.returncode, " ".join(command))
        )
    return result


def require_docker():
    if shutil.which("docker") is None:
        raise SystemExit("docker is required to test the documented publisher command")
    probe = subprocess.run(
        ["docker", "info"],
        capture_output=True,
        text=True,
    )
    if probe.returncode != 0:
        sys.stderr.write(probe.stderr)
        raise SystemExit("docker daemon is not available")


def write_config(path):
    path.write_text(
        "\n".join(
            [
                "[files-config]",
                "podcast_file = files/mypodcast-1.master.mp3",
                "song_file = files/intro.mp3",
                "cover_file = files/cover.png",
                "final_file = {}".format(FINAL_FILE),
                "podcast_bucket = {}".format(BUCKET),
                "",
                "[tag-config]",
                "title = Podcast 1 - Local Stub",
                "artist = Appu Test",
                "album = Local Stub Podcast",
                "track = 1",
                "year = 2026",
                "comment = Docker publisher local S3 stub fixture.",
                "",
            ]
        )
    )


def write_credentials(path, profile="default"):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(
        "\n".join(
            [
                "[{}]".format(profile),
                "aws_access_key_id = testing",
                "aws_secret_access_key = testing",
                "",
            ]
        )
    )
    path.chmod(0o644)


def isolated_env(extra=None):
    env = {}
    skip = {
        "AWS_ENDPOINT_URL",
        "AWS_ACCESS_KEY_ID",
        "AWS_SECRET_ACCESS_KEY",
        "AWS_SESSION_TOKEN",
        "AWS_PROFILE",
        "AWS_SHARED_CREDENTIALS_FILE",
        "AWS_CONFIG_FILE",
    }
    for key, value in os.environ.items():
        if key not in skip:
            env[key] = value
    if extra:
        env.update(extra)
    return env


def generate_mp3(files_dir, filename, frequency, duration):
    # get_jingles() keeps the last 40s of the song file, so the jingle
    # fixture must be at least that long.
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
            "{}:/out".format(files_dir),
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
    generated = files_dir / filename
    if not generated.is_file() or generated.stat().st_size <= 0:
        raise SystemExit("failed to generate {}".format(generated))


def prepare_workspace(workspace):
    cfg_dir = workspace / "data" / "cfg"
    files_dir = workspace / "data" / "files"
    podcast_dir = workspace / "data" / "podcast"
    credentials = workspace / "home" / ".aws" / "credentials"
    for directory in (cfg_dir, files_dir, podcast_dir):
        directory.mkdir(parents=True)
        directory.chmod(0o777)
    write_config(cfg_dir / "config.cfg")
    write_credentials(credentials, profile="default")
    (files_dir / "cover.png").write_bytes(COVER_PNG)
    (files_dir / "cover.png").chmod(0o644)
    generate_mp3(files_dir, "mypodcast-1.master.mp3", 440, 3)
    generate_mp3(files_dir, "intro.mp3", 660, 41)
    return credentials


def documented_docker_run(
    workspace,
    credentials,
    endpoint=None,
    aws_profile=None,
    extra_args=None,
    mount_credentials=True,
):
    command = [
        "docker",
        "run",
        "--rm",
        # The documented mounts stay the same. Extra flags only point the
        # container at the local stub when endpoint is set.
        "-v",
        "{}:/home/appu/cfg".format(workspace / "data" / "cfg"),
    ]
    if mount_credentials:
        command.extend(
            [
                "-v",
                "{}:/home/appu/.aws/credentials".format(credentials),
            ]
        )
    if aws_profile:
        command.extend(["-e", "AWS_PROFILE={}".format(aws_profile)])
    if endpoint:
        command.extend(
            [
                "--add-host=host.docker.internal:host-gateway",
                "-e",
                "AWS_ENDPOINT_URL={}".format(endpoint),
                "-e",
                "AWS_DEFAULT_REGION=eu-central-1",
                "-e",
                "AWS_EC2_METADATA_DISABLED=true",
            ]
        )
    command.extend(
        [
            "-v",
            "{}:/home/appu/files".format(workspace / "data" / "files"),
            "-v",
            "{}:/home/appu/podcast".format(workspace / "data" / "podcast"),
            IMAGE,
        ]
    )
    if extra_args:
        command.extend(extra_args)
    return command


def run_allow_failure(command, cwd=None, env=None):
    return subprocess.run(
        command,
        cwd=cwd,
        env=env,
        capture_output=True,
        text=True,
    )


def assert_upload(workspace, stub):
    output = workspace / "data" / FINAL_FILE
    if not output.is_file() or output.stat().st_size <= 0:
        raise SystemExit("edited MP3 was not written to {}".format(output))

    stored = stub.objects.get((BUCKET, FINAL_FILE))
    if stored is None:
        raise SystemExit(
            "stub did not receive s3://{}/{}; objects={}".format(
                BUCKET, FINAL_FILE, sorted(stub.objects)
            )
        )
    if stored["content_type"] != "audio/mpeg":
        raise SystemExit(
            "uploaded Content-Type = {!r}, want audio/mpeg".format(
                stored["content_type"]
            )
        )
    if stored["body"] != output.read_bytes():
        raise SystemExit("uploaded object bytes do not match the edited MP3")


def main():
    require_docker()
    root = repo_root()
    print("Building {}".format(IMAGE))
    run(
        [
            "docker",
            "build",
            "-t",
            IMAGE,
            "appu/.",
        ],
        cwd=str(root),
    )

    stub = LocalS3Stub()
    port = stub.start()
    try:
        with tempfile.TemporaryDirectory(prefix="appu-docker-publisher-") as tmp:
            workspace = Path(tmp)
            credentials = prepare_workspace(workspace)
            endpoint = "http://host.docker.internal:{}".format(port)
            docker_env = isolated_env()

            print(
                "Running documented docker publisher with [default] "
                "credentials and AWS_PROFILE unset against {}".format(endpoint)
            )
            result = run(
                documented_docker_run(workspace, credentials, endpoint),
                env=docker_env,
            )
            if result.stdout:
                print(result.stdout, end="")
            if result.stderr:
                print(result.stderr, end="")
            assert_upload(workspace, stub)

            print(
                "Running documented docker publisher with an [appu] "
                "credentials file and AWS_PROFILE=appu"
            )
            write_credentials(credentials, profile="appu")
            stub.objects.clear()
            result = run(
                documented_docker_run(
                    workspace,
                    credentials,
                    endpoint,
                    aws_profile="appu",
                ),
                env=isolated_env({"AWS_PROFILE": "appu"}),
            )
            if result.stdout:
                print(result.stdout, end="")
            if result.stderr:
                print(result.stderr, end="")
            assert_upload(workspace, stub)

            print(
                "Running documented docker publisher with an [appu] "
                "credentials file and AWS_PROFILE unset"
            )
            stub.objects.clear()
            failed = run_allow_failure(
                documented_docker_run(workspace, credentials, endpoint),
                env=docker_env,
            )
            if failed.stdout:
                print(failed.stdout, end="")
            if failed.stderr:
                print(failed.stderr, end="")
            if failed.returncode == 0:
                raise SystemExit(
                    "documented Docker publisher succeeded with an [appu] "
                    "credentials file when AWS_PROFILE was not passed"
                )
            if stub.objects.get((BUCKET, FINAL_FILE)) is not None:
                raise SystemExit(
                    "stub received an upload from an [appu] credentials "
                    "file when AWS_PROFILE was not passed"
                )

            print("Running documented docker publisher --no-upload without AWS credentials")
            no_upload = run(
                documented_docker_run(
                    workspace,
                    credentials,
                    extra_args=[
                        "/usr/local/bin/python",
                        "/home/appu/appu.py",
                        "--no-upload",
                    ],
                    mount_credentials=False,
                ),
                env=docker_env,
            )
            if no_upload.stdout:
                print(no_upload.stdout, end="")
            if no_upload.stderr:
                print(no_upload.stderr, end="")
            output = workspace / "data" / FINAL_FILE
            if not output.is_file() or output.stat().st_size <= 0:
                raise SystemExit(
                    "--no-upload did not write the edited MP3 to {}".format(output)
                )
    finally:
        stub.stop()

    print(
        "documented Docker publisher uploaded {} to local stub bucket {} "
        "with Content-Type audio/mpeg for [default] and AWS_PROFILE=appu, "
        "rejected the named profile when AWS_PROFILE was not passed, and "
        "--no-upload succeeded with no AWS credentials".format(FINAL_FILE, BUCKET)
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
