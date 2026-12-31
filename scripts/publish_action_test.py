#!/usr/bin/env python3
"""Prepare, assert, and stop the local stubs used by the publish Action job.

The GitHub Actions workflow invokes the composite Action between prepare
and assert. This harness reuses the publish-sequence fixture servers,
dummy credentials, and output checks so the Action is tested with the
same local Drive, HTTP, HTTPS, and AWS stubs.
"""

from __future__ import annotations

import argparse
import json
import os
import signal
import sys
import threading
import time
from pathlib import Path

SCRIPT_DIR = Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))

import publish_sequence_test as seq


READY_NAME = "ready"
STOP_NAME = "stop"
STATE_NAME = "state.json"
PID_NAME = "prepare.pid"
PERSIST_NAME = "aws-stub"
W3C_PERSIST_NAME = "w3c-stub"
WORKSPACE_NAME = "workspace"
WAIT_SECONDS = 180


class PersistedAWSStub:
    """Read-only view of LocalAWSStub files written for a later process."""

    def __init__(self, persist_dir):
        persist_dir = Path(persist_dir)
        self.objects = {}
        index_path = persist_dir / "index.json"
        if index_path.is_file():
            index = json.loads(index_path.read_text())
            for item in index.get("objects", []):
                bucket = item["bucket"]
                key = item["key"]
                object_path = persist_dir / "objects" / bucket / key
                meta_path = Path(str(object_path) + ".meta.json")
                content_type = ""
                if meta_path.is_file():
                    content_type = json.loads(meta_path.read_text()).get(
                        "content_type", ""
                    )
                self.objects[(bucket, key)] = {
                    "body": object_path.read_bytes() if object_path.is_file() else b"",
                    "content_type": content_type,
                }
        invalidations_path = persist_dir / "invalidations.json"
        unexpected_path = persist_dir / "unexpected.json"
        self.invalidations = (
            json.loads(invalidations_path.read_text())
            if invalidations_path.is_file()
            else []
        )
        self.unexpected = (
            json.loads(unexpected_path.read_text())
            if unexpected_path.is_file()
            else []
        )


class PersistedW3CStub:
    """Read-only view of LocalW3CStub requests written for a later process."""

    def __init__(self, persist_dir):
        requests_path = Path(persist_dir) / "requests.json"
        self.requests = (
            json.loads(requests_path.read_text())
            if requests_path.is_file()
            else []
        )


def fail(message):
    raise SystemExit(message)


def state_paths(state_dir):
    state_dir = Path(state_dir)
    return {
        "dir": state_dir,
        "ready": state_dir / READY_NAME,
        "stop": state_dir / STOP_NAME,
        "state": state_dir / STATE_NAME,
        "pid": state_dir / PID_NAME,
        "persist": state_dir / PERSIST_NAME,
        "w3c_persist": state_dir / W3C_PERSIST_NAME,
        "workspace": state_dir / WORKSPACE_NAME,
    }


def write_json(path, payload):
    path.write_text(json.dumps(payload, indent=2) + "\n")


def read_state(state_dir):
    paths = state_paths(state_dir)
    if not paths["state"].is_file():
        fail("publish Action state is missing: {}".format(paths["state"]))
    return json.loads(paths["state"].read_text())


def prepare_env(state):
    env = seq.isolated_env(
        {
            "SCRIPT_HTML": state["script_html"],
            "AWS_ENDPOINT_URL": state["aws_endpoint"],
            "W3C_FEED_VALIDATOR_URL": state["w3c_endpoint"],
            "PUBLISH_ACTION_EPISODE": seq.TRACK,
            "PUBLISH_ACTION_FEED": seq.FEED_KEY,
            "PUBLISH_ACTION_PODCAST_YAML": state["podcast_yaml"],
            "PUBLISH_ACTION_DRIVE_CREDENTIALS": state["drive_credentials"],
            "PUBLISH_ACTION_AWS_CREDENTIALS": state["aws_credentials"],
            "PUBLISH_ACTION_WORKING_DIRECTORY": state["workspace"],
        }
    )
    return env


def write_github_env(state):
    env = prepare_env(state)
    github_env = os.environ.get("GITHUB_ENV")
    lines = []
    for key in (
        "SCRIPT_HTML",
        "AWS_ENDPOINT_URL",
        "W3C_FEED_VALIDATOR_URL",
        "AWS_ACCESS_KEY_ID",
        "AWS_SECRET_ACCESS_KEY",
        "AWS_EC2_METADATA_DISABLED",
        "AWS_DEFAULT_REGION",
        "AWS_REGION",
        # Do not export the sequence-test HTTP(S) proxy sink. The Action
        # still needs the public network to build local artifacts and the
        # Docker image. SCRIPT_HTML and AWS_ENDPOINT_URL keep Drive and AWS
        # on the local stubs.
        "PUBLISH_ACTION_EPISODE",
        "PUBLISH_ACTION_FEED",
        "PUBLISH_ACTION_PODCAST_YAML",
        "PUBLISH_ACTION_DRIVE_CREDENTIALS",
        "PUBLISH_ACTION_AWS_CREDENTIALS",
        "PUBLISH_ACTION_WORKING_DIRECTORY",
    ):
        value = env[key]
        if "\n" in value:
            fail("environment value for {} contains a newline".format(key))
        lines.append("{}={}".format(key, value))
    text = "\n".join(lines) + "\n"
    if github_env:
        with open(github_env, "a", encoding="utf-8") as handle:
            handle.write(text)
    else:
        sys.stdout.write(text)


def watch_workspace(workspace, fixtures, certfile, stop_flag):
    files_dir = workspace / "data" / "files"
    ca_dest = files_dir / "local-ca.pem"
    episode_path = workspace / "data" / "podcast" / seq.EPISODE_MP3
    route = "/podcast/{}".format(seq.EPISODE_MP3)
    while not stop_flag["stop"]:
        if files_dir.is_dir() and not ca_dest.is_file() and certfile.is_file():
            ca_dest.write_bytes(certfile.read_bytes())
            ca_dest.chmod(0o644)
        if episode_path.is_file() and episode_path.stat().st_size > 0:
            fixtures.routes[route] = episode_path.read_bytes()
        time.sleep(0.005)


def wait_for_ready(state_dir):
    paths = state_paths(state_dir)
    deadline = time.time() + WAIT_SECONDS
    while time.time() < deadline:
        if paths["ready"].is_file() and paths["state"].is_file():
            return
        pid = None
        if paths["pid"].is_file():
            pid_text = paths["pid"].read_text().strip()
            if pid_text:
                pid = int(pid_text)
                try:
                    os.kill(pid, 0)
                except OSError:
                    log_path = paths["dir"] / "prepare.log"
                    if log_path.is_file():
                        sys.stderr.write(log_path.read_text())
                    fail("publish Action prepare process exited before becoming ready")
        time.sleep(0.2)
    log_path = paths["dir"] / "prepare.log"
    if log_path.is_file():
        sys.stderr.write(log_path.read_text())
    fail("timed out waiting for publish Action stubs to become ready")


def prepare(state_dir):
    seq.require_tool("go")
    seq.require_tool("openssl")
    seq.require_docker()
    seq.ensure_docker_host()

    paths = state_paths(state_dir)
    paths["dir"].mkdir(parents=True, exist_ok=True)
    for marker in (paths["ready"], paths["stop"]):
        if marker.exists():
            marker.unlink()
    paths["pid"].write_text("{}\n".format(os.getpid()))

    root = seq.repo_root()
    feed_bytes = (root / "test_data" / "local-feed.xml").read_bytes()
    script_html = (root / "test_data" / "episode-script.html").resolve()

    workspace = paths["workspace"]
    if workspace.exists():
        seq.fail("publish Action workspace already exists: {}".format(workspace))
    workspace.mkdir(parents=True)
    audio_dir = workspace / "audio"
    audio_dir.mkdir()
    home = workspace / "home"
    credentials = home / ".aws" / "credentials"
    seq.write_credentials(credentials)
    drive_credentials = workspace / "drive-credentials.json"
    drive_credentials.write_text("{}\n")
    certfile = workspace / "local-ca.pem"
    keyfile = workspace / "local-ca.key"
    seq.write_local_tls_cert(certfile, keyfile)

    fixtures = seq.FixtureHTTPServer()
    aws_stub = seq.LocalAWSStub(persist_dir=paths["persist"])
    w3c_stub = seq.LocalW3CStub(persist_dir=paths["w3c_persist"])
    audio_fixtures = None
    stop_flag = {"stop": False}

    def handle_stop(signum, frame):
        stop_flag["stop"] = True

    signal.signal(signal.SIGTERM, handle_stop)
    signal.signal(signal.SIGINT, handle_stop)

    http_port = fixtures.start()
    aws_port = aws_stub.start()
    w3c_port = w3c_stub.start()
    host_http = "http://{}:{}".format(seq.DOCKER_HOST, http_port)
    host_aws = "http://{}:{}".format(seq.DOCKER_HOST, aws_port)
    local_w3c = "http://127.0.0.1:{}".format(w3c_port)

    try:
        audio_fixtures = seq.FixtureHTTPServer(
            certfile=str(certfile),
            keyfile=str(keyfile),
        )
        https_port = audio_fixtures.start()
        host_https = "https://{}:{}".format(seq.DOCKER_HOST, https_port)

        seq.build_image()
        print("Generating local master and jingle fixtures")
        master_bytes = seq.generate_mp3(audio_dir, seq.MASTER_NAME, 440, 3)
        intro_bytes = seq.generate_mp3(audio_dir, "intro.mp3", 660, 41)
        (workspace / seq.MASTER_NAME).write_bytes(master_bytes)
        fixtures.routes.update(
            {
                "/podcast/feed.xml": feed_bytes,
                "/media/cover.png": seq.COVER_PNG,
            }
        )
        audio_fixtures.routes.update(
            {
                "/masters/{}".format(seq.MASTER_NAME): master_bytes,
                "/media/intro.mp3": intro_bytes,
            }
        )
        seq.write_podcast_yaml(workspace / "podcast.yaml", host_http, host_https)

        watcher = threading.Thread(
            target=watch_workspace,
            args=(workspace, fixtures, certfile, stop_flag),
            daemon=True,
        )
        watcher.start()

        state = {
            "workspace": str(workspace),
            "script_html": str(script_html),
            "podcast_yaml": str(workspace / "podcast.yaml"),
            "drive_credentials": str(drive_credentials),
            "aws_credentials": str(credentials),
            "feed_url": "{}/podcast/feed.xml".format(host_http),
            "episode_url": "{}/podcast/{}".format(host_http, seq.EPISODE_MP3),
            "http_base": host_http,
            "https_base": host_https,
            "aws_endpoint": host_aws,
            "w3c_endpoint": local_w3c,
            "persist_dir": str(paths["persist"]),
            "w3c_persist_dir": str(paths["w3c_persist"]),
            "feed_bytes_path": str(root / "test_data" / "local-feed.xml"),
        }
        write_json(paths["state"], state)
        paths["ready"].write_text("ready\n")
        print("publish Action stubs are ready in {}".format(workspace))

        while not stop_flag["stop"] and not paths["stop"].is_file():
            time.sleep(0.2)
        stop_flag["stop"] = True
        watcher.join(timeout=2)
    finally:
        fixtures.stop()
        if audio_fixtures is not None:
            audio_fixtures.stop()
        aws_stub.stop()
        w3c_stub.stop()
        if paths["ready"].exists():
            paths["ready"].unlink()
    return 0


def assert_outputs(state_dir):
    state = read_state(state_dir)
    workspace = Path(state["workspace"])
    persist_dir = Path(state["persist_dir"])
    stub = PersistedAWSStub(persist_dir)
    feed_bytes = Path(state["feed_bytes_path"]).read_bytes()

    for command in ("epidator", "feedupdater", "feedvalidator", "uploader"):
        binary = workspace / command
        if not binary.is_file():
            fail("Action did not place ./{} in {}".format(command, workspace))

    seq.assert_episode_yaml(workspace, state["http_base"], state["https_base"])
    seq.assert_generated_config(workspace, state["https_base"])
    edited = seq.assert_edited_mp3(workspace, stub)
    seq.assert_updated_feed(
        workspace,
        state["episode_url"],
        len(edited),
        feed_bytes,
    )
    seq.assert_w3c_stub(
        PersistedW3CStub(state["w3c_persist_dir"]),
        (workspace / "new_feed.xml").read_text(),
    )
    seq.assert_uploaded_feed(workspace, stub)
    print(
        "publish Action completed with local fixtures: "
        "episode YAML, config.cfg, edited MP3, uploaded objects, and updated feed"
    )
    return 0


def stop_prepare(state_dir):
    paths = state_paths(state_dir)
    paths["dir"].mkdir(parents=True, exist_ok=True)
    paths["stop"].write_text("stop\n")
    pid = None
    if paths["pid"].is_file():
        pid_text = paths["pid"].read_text().strip()
        if pid_text:
            pid = int(pid_text)
    if pid is not None:
        deadline = time.time() + 20
        while time.time() < deadline:
            try:
                os.kill(pid, 0)
            except OSError:
                return 0
            time.sleep(0.2)
        try:
            os.kill(pid, signal.SIGTERM)
        except OSError:
            return 0
        deadline = time.time() + 10
        while time.time() < deadline:
            try:
                os.kill(pid, 0)
            except OSError:
                return 0
            time.sleep(0.2)
        try:
            os.kill(pid, signal.SIGKILL)
        except OSError:
            return 0
    return 0


def parse_args(argv):
    parser = argparse.ArgumentParser(
        description="Prepare or assert the local publish Action CI stubs."
    )
    parser.add_argument(
        "command",
        choices=("prepare", "wait", "export-env", "assert", "stop"),
    )
    parser.add_argument(
        "--state-dir",
        required=True,
        help="Directory used to keep stub state across workflow steps.",
    )
    return parser.parse_args(argv)


def main(argv=None):
    args = parse_args(sys.argv[1:] if argv is None else argv)
    if args.command == "prepare":
        return prepare(args.state_dir)
    if args.command == "wait":
        wait_for_ready(args.state_dir)
        return 0
    if args.command == "export-env":
        write_github_env(read_state(args.state_dir))
        return 0
    if args.command == "assert":
        return assert_outputs(args.state_dir)
    if args.command == "stop":
        return stop_prepare(args.state_dir)
    fail("unknown command {}".format(args.command))


if __name__ == "__main__":
    sys.exit(main())
