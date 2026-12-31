# 🎧 APPu

APPu, **A**utomatic **P**odcast **Pu**blisher, is a tool used to automate podcast episodes' publishing, as we do at the [EDyO](http://www.entredevyops.es) podcast.

## 📖 Description

This tool automates the podcast episode publication workflow:

1. **⬇️ Downloads and merges audio**: Retrieves the master recording, intro, and outro tracks from local paths, HTTPS URLs, or S3.
2. **🎛️ Processes audio**: Joins tracks together, normalizes volume levels, y recorta silencios largos de forma suave.
3. **📝 Embeds metadata**: Fills ID3 tags with episode information and embeds cover artwork.
4. **☁️ Optionally uploads**: Publishes the final audio file to an S3 bucket (can be skipped with `--no-upload` flag).

All configuration is managed through a single INI-format `config.cfg` file.

## ✅ Requirements

You'll need:
* 🐍 Python 3.12
* 📦 Dependencies listed in `requirements.txt` (installed automatically in Docker)
* 🔑 AWS credentials (if uploading to S3). See [AWS credentials](../README.md#aws-credentials) in the repository README.
* 🐳 [Optional] Docker for containerized execution

**Supported Audio Sources:**
- 📁 Local files
- 🌐 HTTPS URLs
- ☁️ S3 URLs (requires AWS credentials)

**Supported input formats:**
- `.mp3`, `.mp4`, and `.m4a` for the master (`podcast_file`) and jingle (`song_file`)
- MP4 files with a video track are decoded from the audio track
- The edited episode is still exported as MP3

Remote audio sources for the publisher, including master, intro, and jingle
URLs, should use HTTPS.

## 🚀 Usage

### ⚡ Quick Start (Python)

1. **Create a `config.cfg`** file (see Configuration section below)

2. **Run directly with Python:**
   ```bash
   # From the project root
   python appu/appu.py
   
   # Or from the appu directory
   cd appu && python appu.py
   ```

3. **Skip S3 upload** (generate file locally only):
   ```bash
   python appu/appu.py --no-upload
   ```

4. **Enable debug output:**
   ```bash
   python appu/appu.py -debug
   ```

A host Python run uses the boto3 default chain, including `AWS_PROFILE` and `AWS_SHARED_CREDENTIALS_FILE`. The documented publish sequence runs this publisher in Docker. See [AWS credentials](../README.md#aws-credentials).

### 🐳 Docker Usage

These commands match the [publish pipeline](../README.md#publish-pipeline) in the repository README. Run them from the repository root so the `data/` mounts resolve.

1. Build the image:
   ```bash
   docker build -t ghcr.io/edyo/appu:local appu/.
   ```

   From this `appu/` directory, the equivalent build is:
   ```bash
   docker build -t ghcr.io/edyo/appu:local .
   ```

2. Run the container with the same four mounts as the documented publish sequence. The image default command is `/usr/local/bin/python /home/appu/appu.py`. Put `config.cfg` in `data/cfg/`, local assets in `data/files/`, and write the edited episode under `data/podcast/`:
   ```bash
   docker run --rm \
     -v ${PWD}/data/cfg:/home/appu/cfg \
     -v ${HOME}/.aws/credentials:/home/appu/.aws/credentials \
     -e AWS_PROFILE \
     -v ${PWD}/data/files:/home/appu/files \
     -v ${PWD}/data/podcast:/home/appu/podcast \
     ghcr.io/edyo/appu:local
   ```

   The credentials file stays mounted at `/home/appu/.aws/credentials`. `-e AWS_PROFILE` passes the documented host profile into the container when `AWS_PROFILE` is set. Leave `AWS_PROFILE` unset to use the `[default]` profile from that mounted file. Docker does not inherit host `AWS_SHARED_CREDENTIALS_FILE`. If the credentials file is not `${HOME}/.aws/credentials`, change the credentials mount source to that file. Inside the container the file is always `/home/appu/.aws/credentials`. See [AWS credentials](../README.md#aws-credentials).

   To skip S3 upload, keep those mounts and pass `--no-upload` to the default image command:
   ```bash
   docker run --rm \
     -v ${PWD}/data/cfg:/home/appu/cfg \
     -v ${HOME}/.aws/credentials:/home/appu/.aws/credentials \
     -e AWS_PROFILE \
     -v ${PWD}/data/files:/home/appu/files \
     -v ${PWD}/data/podcast:/home/appu/podcast \
     ghcr.io/edyo/appu:local \
     /usr/local/bin/python /home/appu/appu.py --no-upload
   ```

   `--no-upload` still needs the `cfg`, `files`, and `podcast` mounts because the container reads `./cfg/config.cfg` and the example configuration uses `files/` and `podcast/` paths. `--no-upload` skips AWS credentials for the upload step. S3 source URLs still need credentials to download.

## ⚙️ Configuration

Create a `config.cfg` file in INI format with the following sections:

### 📂 `[files-config]` Section

| Key | Description | Example |
|-----|-------------|---------|
| `podcast_file` | URL or path to master recording (HTTPS or S3; `.mp3`, `.mp4`, or `.m4a`) | `https://cdn.example.com/podcast.mp3` |
| `song_file` | URL or path to jingles (first 1s = intro, last 4s = outro; `.mp3`, `.mp4`, or `.m4a`) | `files/intro.mp3` |
| `cover_file` | Path to cover artwork image | `files/cover.png` |
| `final_file` | Output filename for final episode | `podcast/episode-001.mp3` |
| `podcast_bucket` | S3 bucket name (leave empty to skip upload) | `my-podcast-episodes` |

### 🏷️ `[tag-config]` Section

| Key | Description | Example |
|-----|-------------|---------|
| `title` | Episode title | `Episode 001 - My Podcast` |
| `artist` | Author/host name(s) | `John Doe` |
| `album` | Podcast name | `My Podcast` |
| `track` | Episode number | `1` |
| `year` | Publication year | `2026` |
| `comment` | Episode summary/description | `In this episode we discuss...` |

### Example Configuration

```ini
[files-config]
podcast_file   = https://cdn.example.com/masters/episode-001.master.mp3
song_file      = files/intro.mp3
cover_file     = files/cover.png
final_file     = podcast/episode-001.mp3
podcast_bucket = my-podcast-episodes

[tag-config]
title   = Episode 001 - My Podcast
artist  = John Doe
album   = My Podcast
track   = 1
year    = 2026
comment = A great episode about podcasting.
```

## 🎛️ Flags & Options

- **`--no-upload`**: Generate the final audio file without uploading to S3. Useful for testing or local publishing.
- **`-debug`**: Enable debug logging for troubleshooting.

## 🔊 Audio Processing Defaults

- **Recorte de silencios**: detecta tramos muy silenciosos con un umbral de `audio.dBFS - 25` (mínimo -65 dB) para evitar cortar finales de frase en voz baja.
- **Longitud máxima de silencio**: los silencios se recortan a **900 ms**, conservando **200 ms** en cada borde para mantener respiraciones y colas naturales.
- **Suavizado**: se aplican fades de **30 ms** en los bordes, sin solape, para evitar cortes bruscos.
- **Silencio de cola**: se añaden **4 s** de silencio al final del audio exportado (se aplica después de normalizar y recortar silencios).
- **Crossfades ajustados**: entrada del podcast con **800 ms** de crossfade para que la intro no se corte en seco, y entrada del outro con **500 ms** para evitar que el jingle tape los últimos segundos.
- **Headroom y compresión suave**: se normaliza a **-3 dBFS** y se aplica compresión ligera (umbral -18 dB, ratio 3:1, attack 5 ms, release 120 ms) para evitar crepitaciones por saturación sin aplastar la dinámica.

> Si necesitas ajustar la sensibilidad o la duración de las pausas, modifica los valores por defecto de `clamp_silence` y `add_tail_silence` en `appu/audio.py` (parámetros `max_silence_ms`, `edge_keep_ms`, `crossfade_ms` y `silence_thresh`).

## ✨ Recent Features

### 🆕 New in Latest Version

- **`--no-upload` Flag**: Run the tool to generate the final audio file without uploading to S3. Perfect for testing configurations or local-only workflows.
- **Smart Config File Discovery**: The tool now searches for `config.cfg` in multiple standard locations (`./cfg/config.cfg`, `./config.cfg`, `./appu/config.cfg`), so you can run it from different directories.
- **macOS File Filtering**: Added `.gitignore` entries for macOS system files (`.DS_Store`, `.Spotlight-V100`, `._*`, etc.) to keep the repository clean.

## 🔧 Troubleshooting

### ❌ Config file not found
Ensure `config.cfg` exists in one of these locations:
- `./cfg/config.cfg` (from project root)
- `./config.cfg` (from project root)
- `./appu/config.cfg` (from project root)

Run with `-debug` flag to see which paths are being checked.

### ❌ S3 Upload Fails
- ✓ Verify AWS credentials are properly configured. For the documented Docker run, mount the credentials file and set `AWS_PROFILE` when that file uses a named profile such as `[appu]`. Leave `AWS_PROFILE` unset when the mounted file has `[default]`.
- ✓ If the host credentials file is not `${HOME}/.aws/credentials`, set `AWS_SHARED_CREDENTIALS_FILE` for a host Python run, and change the Docker credentials mount source to that same file. Host `AWS_SHARED_CREDENTIALS_FILE` does not change the Docker mount.
- ✓ See [AWS credentials](../README.md#aws-credentials) for named profiles, the default profile, host environment keys, and config-file profiles.
- ✓ Check that `podcast_bucket` is not empty
- ✓ Ensure the S3 bucket exists and your credentials have write permissions
- ✓ Use `--no-upload` to skip upload and focus on audio processing. `--no-upload` skips AWS credentials for the upload step. S3 source URLs still need credentials to download.

## 🛠️ Development

### ✅ Running Tests

```bash
cd appu
python -m pytest tests/
```

The documented Docker publisher command can be checked against a local S3 stub, without real AWS credentials:

```bash
python3 scripts/docker_publisher_test.py
```

That script builds `appu/.`, mounts the documented volumes, and uploads to a local bucket when `AWS_ENDPOINT_URL` points at the stub. Production uploads still use the default AWS endpoint when `AWS_ENDPOINT_URL` is unset.

CI also measures coverage for `audio`, `cli`, `publish`, and `appu`, then uploads that report to Coveralls together with the Go coverage. The workflow fails if Python, Go, or combined coverage drops below the recorded baseline.

### 📦 Project Structure

```
appu/
├── appu.py              # Main entry point
├── audio.py             # Audio processing functions
├── cli.py               # CLI parsing and config loading
├── publish.py           # S3 upload functionality
├── config.cfg           # Example configuration
├── requirements.txt     # Python dependencies
└── tests/               # Unit tests
```

## 📄 License

See LICENSE.md in the project root.
