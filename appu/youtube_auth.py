"""Authorize Appu to upload videos to a YouTube channel."""

import argparse
import base64
import datetime
import hashlib
import http.server
import json
import os
import secrets
import time
import urllib.error
import urllib.parse
import urllib.request
import webbrowser
from pathlib import Path


YOUTUBE_UPLOAD_SCOPE = "https://www.googleapis.com/auth/youtube.upload"
YOUTUBE_MANAGE_SCOPE = "https://www.googleapis.com/auth/youtube.force-ssl"
YOUTUBE_SCOPES = "{} {}".format(YOUTUBE_UPLOAD_SCOPE, YOUTUBE_MANAGE_SCOPE)


class OAuthCallbackHandler(http.server.BaseHTTPRequestHandler):
    response_data = {}

    def do_GET(self):
        query = urllib.parse.parse_qs(urllib.parse.urlparse(self.path).query)
        self.response_data.update({key: value[0] for key, value in query.items() if value})
        body = b"Authorization received. You may close this tab and return to Appu."
        self.send_response(200)
        self.send_header("Content-Type", "text/plain; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


def _parse_args():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--client-secrets",
        default="./cfg/youtube-client-secret.json",
        help="OAuth Desktop app JSON downloaded from Google Cloud",
    )
    parser.add_argument(
        "--token-file",
        default=str(Path.home() / ".config" / "appu" / "youtube-token.json"),
        help="Destination for the authorized user token",
    )
    return parser.parse_args()


def main():
    args = _parse_args()
    with open(args.client_secrets, "r", encoding="utf-8") as credentials_file:
        root = json.load(credentials_file)
    client = root.get("installed") or root.get("web")
    if not client or not client.get("client_id") or not client.get("client_secret"):
        raise SystemExit("OAuth client JSON is missing required fields")
    if not any(uri.startswith("http://localhost") for uri in client.get("redirect_uris", [])):
        raise SystemExit("OAuth client must allow a localhost redirect URI")

    state = secrets.token_urlsafe(32)
    verifier = secrets.token_urlsafe(64)
    challenge = base64.urlsafe_b64encode(
        hashlib.sha256(verifier.encode("ascii")).digest()
    ).decode("ascii").rstrip("=")

    OAuthCallbackHandler.response_data = {}
    server = http.server.HTTPServer(("127.0.0.1", 0), OAuthCallbackHandler)
    server.timeout = 1
    redirect_uri = "http://localhost:{}/".format(server.server_address[1])
    params = {
        "client_id": client["client_id"],
        "redirect_uri": redirect_uri,
        "response_type": "code",
        "scope": YOUTUBE_SCOPES,
        "access_type": "offline",
        "prompt": "consent",
        "state": state,
        "code_challenge": challenge,
        "code_challenge_method": "S256",
    }
    auth_url = client.get(
        "auth_uri", "https://accounts.google.com/o/oauth2/auth"
    ) + "?" + urllib.parse.urlencode(params)
    print("Authorize Appu in the browser window that opens.")
    print("If it does not open, visit this URL:\n{}".format(auth_url))
    webbrowser.open(auth_url)

    deadline = time.time() + 300
    callback = OAuthCallbackHandler.response_data
    try:
        while time.time() < deadline and "code" not in callback and "error" not in callback:
            server.handle_request()
    finally:
        server.server_close()

    if callback.get("state") != state:
        raise SystemExit("Authorization failed because the state did not match")
    if callback.get("error"):
        raise SystemExit("Google authorization failed: {}".format(callback["error"]))
    if not callback.get("code"):
        raise SystemExit("Authorization timed out")

    token_form = urllib.parse.urlencode({
        "code": callback["code"],
        "client_id": client["client_id"],
        "client_secret": client["client_secret"],
        "redirect_uri": redirect_uri,
        "grant_type": "authorization_code",
        "code_verifier": verifier,
    }).encode("utf-8")
    token_request = urllib.request.Request(
        client.get("token_uri", "https://oauth2.googleapis.com/token"),
        data=token_form,
        headers={"Content-Type": "application/x-www-form-urlencoded"},
    )
    try:
        with urllib.request.urlopen(token_request, timeout=30) as response:
            token = json.loads(response.read())
    except (urllib.error.URLError, ValueError) as error:
        raise SystemExit("Google could not exchange the authorization code") from error

    if not token.get("access_token") or not token.get("refresh_token"):
        raise SystemExit("Google returned no access or refresh token")
    expires_at = datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(
        seconds=int(token.get("expires_in", 3600))
    )
    normalized = {
        "token": token["access_token"],
        "refresh_token": token["refresh_token"],
        "token_uri": client.get("token_uri", "https://oauth2.googleapis.com/token"),
        "client_id": client["client_id"],
        "client_secret": client["client_secret"],
        "scopes": token.get("scope", YOUTUBE_SCOPES).split(),
        "expiry": expires_at.isoformat(timespec="seconds").replace("+00:00", "Z"),
    }

    token_path = Path(args.token_file).expanduser()
    token_path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    os.chmod(token_path.parent, 0o700)
    temporary_path = token_path.with_name(token_path.name + ".tmp")
    temporary_path.write_text(json.dumps(normalized), encoding="utf-8")
    os.chmod(temporary_path, 0o600)
    temporary_path.replace(token_path)
    os.chmod(token_path, 0o600)
    print("YouTube upload authorization saved to {}".format(token_path))


if __name__ == "__main__":
    main()
