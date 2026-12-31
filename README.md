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

### Publish pipeline

The following are some environment variables you'll need to specify to have this running.

```bash
export PODCAST_YAML=/path/to/your/podcast.yaml
export DRIVE_CREDENTIALS_FILE=/path/to/your/drive_credentials.json
export AWS_PROFILE=appu
```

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
profile from that mounted file.

#### Download and update the feed

```bash
./feedupdater http://my.podcast.com/podcast/feed.xml mypodcast-XX.yaml > new_feed.xml
```

`feedupdater` replaces any existing feed entries with the same GUID before
adding the current metadata. Re-running publication therefore updates the
episode in place and also removes duplicate entries with that GUID.

#### Upload the new feed

```bash
./uploader new_feed.xml feed.xml mypodcast-XX.yaml
```

First argument is the name of the XML file with the new episode entry. The second argument is the bucket key to upload the file to. The Third argument is the episode configuration file.

For local testing without AWS, set `AWS_ENDPOINT_URL` to a stub that accepts S3 uploads and CloudFront invalidations. Leave `AWS_ENDPOINT_URL` unset for the production AWS session.

### Publish episode GitHub Action

The same sequence is available as a composite Action at `.github/actions/publish-episode`. Callers keep checkout, secrets, and downloads of their own configs and master. The Action fetches or builds the appu artifacts and runs the documented commands.

Until the next appu release, pin a commit SHA or branch, or call the checked-out Action. A version pin such as `EDyO/appu/.github/actions/publish-episode@v0.0.8` waits for a later appu release. `v0.0.7` does not contain this Action, `SCRIPT_HTML`, or `AWS_ENDPOINT_URL`.

```yaml
- uses: EDyO/appu/.github/actions/publish-episode@<ref>
  with:
    episode: mypodcast-XX
    feed: feed.xml
    feed-url: http://my.podcast.com/podcast/feed.xml
    podcast-yaml: /path/to/your/podcast.yaml
    drive-credentials: /path/to/your/drive_credentials.json
    aws-credentials: /path/to/your/.aws/credentials
    appu-version: v0.0.7
    working-directory: .
```

| Input | Purpose |
| --- | --- |
| `episode` | Episode id. The Action runs `./epidator <episode>.master.mp3` and later reads `<episode>.yaml`. |
| `feed` | Feed object key passed to `uploader`. |
| `feed-url` | Feed URL passed to `feedupdater`. |
| `podcast-yaml` | Path exported as `PODCAST_YAML`. |
| `drive-credentials` | Path exported as `DRIVE_CREDENTIALS_FILE`. Unused when `SCRIPT_HTML` is set. |
| `aws-credentials` | Host path mounted at `/home/appu/.aws/credentials`. When `AWS_PROFILE` is set, the Action also forwards that profile into the publisher container. |
| `appu-version` | Release tag such as `v0.0.7`, also used as the `ghcr.io/edyo/appu` image tag. The special value `local` builds the three commands and the image from the Action source. |
| `working-directory` | Directory that already contains `<episode>.master.mp3`. Default `.`. |

`SCRIPT_HTML` and `AWS_ENDPOINT_URL` stay environment variables. When a job sets them, the Action uses those values. When they are unset, Drive and real AWS stay on the production path. When `AWS_PROFILE` is set, the Action forwards it into the publisher container on that production path as well as the local stub path. Host `uploader` AWS auth stays the caller's environment.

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
