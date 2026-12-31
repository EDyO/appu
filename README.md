# appu

[![Coverage Status](https://coveralls.io/repos/github/EDyO/appu/badge.svg)](https://coveralls.io/github/EDyO/appu)

**A**utomatic **P**odcast **PU**blisher, aka appu, is a toolkit for podcast edition and publishing.

## Rationale

While running the [Entre Dev y Ops podcast](https://www.entredevyops.es), the authors found interesting to start building a set of tools to make this easier. We hope this might help anyone else.

Currently we start preparing every episode by writing a simple script we store in a shared Drive folder.

We record it using some videoconferencing tool, then we convert the video file to an audio track we store.

We also have an S3 bucket and CDN configured to serve the audio files and the RSS feed. After we published the audio file, we also publish a new article about it in our blog.

Finally, using the tools here, and our own podcast configuration file, we have most of this automated, so the mistakes are the less and we can publish sooner.

## Usage

### Requirements

You'll need the following:

- Docker, for Windows and Mac, you should use Docker Desktop.
- Publishing infrastructure based on an online storage, and a CDN with invalidation features (currently only AWS S3 and CloudFront are supported.)
- Valid credentials for uploading the episodes' audio files and the RSS feed and then invalidating them on the CDN.

We recommend to use some secure online storage for your podcast configuration and specific details.
It's also interesting for sharing the publishing process within teams.

While appu accepts using local files as master copies, we recommend to have them online.
Local files, HTTPS, and S3 sources are currently supported. Remote audio
sources for the Python publisher, including master, intro, and jingle URLs,
should use HTTPS.

The publisher accepts `.mp3`, `.mp4`, and `.m4a` masters and jingles. If an
MP4 file has a video track, appu uses the audio track. Published episode
files, S3 uploads, and feed enclosures stay MP3.

### AWS credentials

`uploader` and the Python publisher look up AWS credentials from the environment. Use `AWS_PROFILE` to choose a named profile in the credentials file. Use `AWS_SHARED_CREDENTIALS_FILE` to point host tools at a credentials file other than `${HOME}/.aws/credentials`.

#### Named profile, documented credentials path

Put the keys under `[appu]` in `${HOME}/.aws/credentials` and export `AWS_PROFILE=appu`. Host `uploader` then uses that profile through the AWS SDK for Go v1 default chain. The documented Docker run mounts that same file and forwards `AWS_PROFILE`, so the container reads `[appu]`. On current `main`, the Publish episode Action does the same when the job environment has `AWS_PROFILE`.

#### Default profile

Leave `AWS_PROFILE` unset to use `[default]` from the credentials file. Host `uploader` uses `[default]` from `${HOME}/.aws/credentials` unless `AWS_SHARED_CREDENTIALS_FILE` points at another file. The documented Docker mount, or Action input `aws-credentials`, must then contain a `[default]` profile. CI fixtures and the current infrastructure Docker path use this default-profile setup.

#### Non-default credentials file on the host

Set `AWS_SHARED_CREDENTIALS_FILE` to that file for host `uploader` and for a host Python publisher run. The documented publish sequence uses Docker, and that Docker run does not inherit `AWS_SHARED_CREDENTIALS_FILE`. Change the Docker mount source, or the Action input `aws-credentials`, to the same file. Inside the container the credentials file is always `/home/appu/.aws/credentials`, so keep the host `AWS_SHARED_CREDENTIALS_FILE` path on the host.

#### Environment keys

`AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` still authenticate host `uploader` through the SDK chain, ahead of the shared credentials file. The documented Docker run still authenticates from the mounted credentials file. Infrastructure already uses this split: host keys for `uploader`, and a mounted credentials file for the container.

#### Config file profiles

The documented Docker run does not mount `~/.aws/config`. Host `uploader` uses AWS SDK for Go v1 and loads `~/.aws/config` only when `AWS_SDK_LOAD_CONFIG` is set. Keep documented profiles in the credentials file.

#### Other environment variables and flags

`AWS_ENDPOINT_URL` is a local stub override, not a credential setting. Leave it unset for production AWS. `--no-upload` skips AWS credentials for the upload step. S3 source URLs still need credentials to download.

The host Python publisher, if you run it outside Docker, uses the boto3 default chain, including `AWS_PROFILE` and `AWS_SHARED_CREDENTIALS_FILE`. The documented publish sequence runs that publisher in Docker.

### Publish pipeline

The following environment variables are required to have this running:

```bash
export PODCAST_YAML=/path/to/your/podcast.yaml
export DRIVE_CREDENTIALS_FILE=/path/to/your/drive_credentials.json
```

AWS credentials are covered in [AWS credentials](#aws-credentials). Set
`AWS_PROFILE` when the credentials file uses a named profile such as
`[appu]`. Leave `AWS_PROFILE` unset when that file uses `[default]`.

For local testing without Google Drive, set `SCRIPT_HTML` to a local HTML
episode script. Leave `SCRIPT_HTML` unset for the production Drive lookup.

#### Collect data for episode

The following command creates the episode configuration file, with the publishing details for this episode calculated. The created file is named with the first part of the filename and in YAML format. In the example command, it would be named `mypodcast-XX.yaml`:


```bash
./epidator mypodcast-XX.master.mp3
```

`epidator` also accepts `mypodcast-XX.master.mp4` and
`mypodcast-XX.master.m4a`. The master URL keeps that input name. The episode
YAML still points at the published `mypodcast-XX.mp3` file.

#### Edit and upload the audio file

```bash
docker build -t ghcr.io/edyo/appu:local appu/.
docker run --rm \
	-v ${PWD}/data/cfg:/home/appu/cfg \
	-v ${HOME}/.aws/credentials:/home/appu/.aws/credentials \
	-e AWS_PROFILE \
	-v ${PWD}/data/files:/home/appu/files \
	-v ${PWD}/data/podcast:/home/appu/podcast \
	ghcr.io/edyo/appu:local
```

The credentials file stays mounted at `/home/appu/.aws/credentials`.
`-e AWS_PROFILE` passes the documented profile into the container when
`AWS_PROFILE` is set. Leave `AWS_PROFILE` unset to use the `[default]`
profile from that mounted file. The documented Docker run does not
inherit host `AWS_SHARED_CREDENTIALS_FILE`. If the credentials file is
not `${HOME}/.aws/credentials`, change the credentials mount source to
that file. See [AWS credentials](#aws-credentials).

#### Download and update the feed

```bash
./feedupdater mypodcast-XX.yaml > new_feed.xml
```

`feedupdater` takes the episode YAML path and reads `feedURL` from the
podcast YAML named by `PODCAST_YAML`. When `PODCAST_YAML` is unset, it
reads `podcast.yaml`. `feedupdater` replaces any existing feed entries
with the same GUID before adding the current metadata. Re-running
publication therefore updates the episode in place and also removes
duplicate entries with that GUID.

#### Validate the new feed

```bash
./feedvalidator new_feed.xml
```

`feedvalidator` runs local RSS checks and the W3C Feed Validator against
`new_feed.xml`. Local errors or W3C errors stop the publish. W3C warnings
print and do not fail the command. If the W3C Feed Validator cannot be
reached after the local checks pass, the command prints a warning and
exits 0 so `uploader` can still run.

#### Upload the new feed

```bash
./uploader new_feed.xml feed.xml mypodcast-XX.yaml
```

First argument is the name of the XML file with the new episode entry. The second argument is the bucket key to upload the file to. The Third argument is the episode configuration file.

For local testing without AWS, set `AWS_ENDPOINT_URL` to a stub that accepts S3 uploads and CloudFront invalidations. Leave `AWS_ENDPOINT_URL` unset for the production AWS session.

### Publish episode GitHub Action

The same sequence is available as a composite Action at `.github/actions/publish-episode`. Callers keep checkout, secrets, and downloads of their own configs and master. The Action fetches or builds the appu artifacts and runs the documented commands.

`v0.0.8` is the live pin and still expects `feed-url` plus the two-argument `feedupdater`. This Action reads `feedURL` from `podcast-yaml`, runs `./feedupdater <episode>.yaml`, then `./feedvalidator new_feed.xml` before `uploader`. This Action needs a later release that contains the one-argument CLI and `feedvalidator`. Until that release exists, callers of this Action should pin a commit SHA or branch, and use `appu-version: local` or another source that contains the new CLI. Named profiles still need a SHA, branch, or a later release, because `v0.0.8` does not forward `AWS_PROFILE`.

```yaml
- uses: EDyO/appu/.github/actions/publish-episode@<ref>
  with:
    episode: mypodcast-XX
    feed: feed.xml
    podcast-yaml: /path/to/your/podcast.yaml
    drive-credentials: /path/to/your/drive_credentials.json
    aws-credentials: /path/to/your/.aws/credentials
    appu-version: local
    working-directory: .
```

| Input | Purpose |
| --- | --- |
| `episode` | Episode id. The Action runs `./epidator <episode>.master.mp3` and later reads `<episode>.yaml`. |
| `feed` | Feed object key passed to `uploader`. |
| `podcast-yaml` | Path exported as `PODCAST_YAML`. `feedupdater` reads `feedURL` from that file. |
| `drive-credentials` | Path exported as `DRIVE_CREDENTIALS_FILE`. Unused when `SCRIPT_HTML` is set. |
| `aws-credentials` | Host path mounted at `/home/appu/.aws/credentials`. When `AWS_PROFILE` is set, the Action also forwards that profile into the publisher container so a named profile in that file is used. The Action does not read `AWS_SHARED_CREDENTIALS_FILE`; pass the credentials file path as this input. |
| `appu-version` | Later release tag that contains the one-argument `feedupdater` and `feedvalidator.linux_amd64`, also used as the `ghcr.io/edyo/appu` image tag. The special value `local` builds the four commands and the image from the Action source. `v0.0.8` binaries still expect the feed URL argument and do not include `feedvalidator`. |
| `working-directory` | Directory that already contains `<episode>.master.mp3`. Default `.`. |

`SCRIPT_HTML`, `AWS_ENDPOINT_URL`, and `W3C_FEED_VALIDATOR_URL` stay environment variables. When a job sets them, the Action uses those values. When they are unset, Drive, real AWS, and the public W3C Feed Validator stay on the production path. Leave `W3C_FEED_VALIDATOR_URL` unset for production. When `AWS_PROFILE` is set, the Action forwards it into the publisher container on that production path as well as the local stub path. A named-profile credentials file also needs `AWS_PROFILE` in the job environment on current `main`. Host `uploader` AWS auth stays the caller's environment. See [AWS credentials](#aws-credentials).

Live publish still pins `EDyO/appu/.github/actions/publish-episode@v0.0.8` until a later appu release. That released Action mounts `aws-credentials` and does not forward `AWS_PROFILE`, so the live pin still needs `[default]` in the file passed as `aws-credentials`.

CI checks the Action with `appu-version: local` against the same local fixtures as the documented publish sequence. That job does not talk to real Drive, S3, CloudFront, or a production episode.

### Other operations

#### Extract audio from video

This converts a video file to an audio file.

```bash
ffmpeg -i recording.mp4 mypodcast-XX.master.mp3
```

#### Get audio for an episode recorded in two video files

This converts a two part video recording into a single audio file.

```bash
ffmpeg -i first_recording.mp4 mypodcast-XX.1.master.mp3
ffmpeg -i second_recording.mp4 mypodcast-XX.2.master.mp3 
ffmpeg -i "concat:mypodcast-XX.1.master.mp3|mypodcast-XX.2.master.mp3" -acodec copy mypodcast-XX.master.mp3
```

## Roadmap

So far we are planning for three versions for the toolkit:

1. current, [v0.x](https://github.com/EDyO/appu/milestone/1),
1. a more stable one, [v1.x](https://github.com/EDyO/appu/milestone/2),
1. [v2.x](https://github.com/EDyO/appu/milestone/3) with more features.
