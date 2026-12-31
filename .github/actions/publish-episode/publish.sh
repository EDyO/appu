#!/usr/bin/env bash
# Run the documented episode publish sequence for the composite Action.
set -euo pipefail

require_input() {
	local name="$1"
	local value="$2"
	if [ -z "${value}" ]; then
		echo "missing required input: ${name}" >&2
		exit 1
	fi
}

require_tool() {
	if ! command -v "$1" >/dev/null 2>&1; then
		echo "$1 is required to publish an episode" >&2
		exit 1
	fi
}

resolve_existing_path() {
	local path="$1"
	if [ -z "${path}" ]; then
		echo ""
		return
	fi
	case "${path}" in
		/*)
			printf '%s\n' "${path}"
			;;
		*)
			if [ -e "${path}" ]; then
				printf '%s\n' "$(cd "$(dirname "${path}")" && pwd)/$(basename "${path}")"
			elif [ -n "${GITHUB_WORKSPACE:-}" ] && [ -e "${GITHUB_WORKSPACE}/${path}" ]; then
				printf '%s\n' "${GITHUB_WORKSPACE}/${path}"
			elif [ -n "${CALLER_PWD}" ] && [ -e "${CALLER_PWD}/${path}" ]; then
				printf '%s\n' "${CALLER_PWD}/${path}"
			else
				printf '%s\n' "$(pwd)/${path}"
			fi
			;;
	esac
}

resolve_working_directory() {
	local path="$1"
	if [ -z "${path}" ]; then
		path="."
	fi
	case "${path}" in
		/*)
			printf '%s\n' "${path}"
			;;
		*)
			if [ -d "${path}" ]; then
				(cd "${path}" && pwd)
			elif [ -n "${GITHUB_WORKSPACE:-}" ] && [ -d "${GITHUB_WORKSPACE}/${path}" ]; then
				(cd "${GITHUB_WORKSPACE}/${path}" && pwd)
			elif [ -d "${CALLER_PWD}/${path}" ]; then
				(cd "${CALLER_PWD}/${path}" && pwd)
			else
				echo "working-directory does not exist: ${path}" >&2
				exit 1
			fi
			;;
	esac
}

appu_source_root() {
	local action_path="${GITHUB_ACTION_PATH:-}"
	if [ -z "${action_path}" ]; then
		echo "GITHUB_ACTION_PATH is required to build local appu artifacts" >&2
		exit 1
	fi
	local root
	root="$(cd "${action_path}/../../.." && pwd)"
	if [ ! -f "${root}/go.mod" ] || [ ! -d "${root}/cmd/epidator" ] || [ ! -f "${root}/appu/Dockerfile" ]; then
		echo "local appu source was not found next to the Action at ${root}" >&2
		exit 1
	fi
	printf '%s\n' "${root}"
}

download_release_asset() {
	local version="$1"
	local asset="$2"
	local dest="$3"
	local url="https://github.com/EDyO/appu/releases/download/${version}/${asset}"
	curl -fsSL -o "${dest}" "${url}"
}

prepare_release_artifacts() {
	local version="$1"
	require_tool curl
	require_tool docker
	local command
	for command in epidator feedupdater uploader; do
		download_release_asset "${version}" "${command}.linux_amd64" "${command}.linux_amd64"
		chmod +x "${command}.linux_amd64"
		mv "${command}.linux_amd64" "${command}"
	done
	docker pull "ghcr.io/edyo/appu:${version}"
}

prepare_local_artifacts() {
	require_tool go
	require_tool docker
	local root
	root="$(appu_source_root)"
	local command
	for command in epidator feedupdater uploader; do
		(cd "${root}" && go build -o "${WORKDIR}/${command}" "./cmd/${command}")
	done
	(cd "${root}" && docker build -t ghcr.io/edyo/appu:local appu/.)
}

run_publisher() {
	local image="$1"
	local credentials="$2"
	local docker_args=(
		docker run --rm
		-v "${WORKDIR}/data/cfg:/home/appu/cfg"
		-v "${credentials}:/home/appu/.aws/credentials"
		-v "${WORKDIR}/data/files:/home/appu/files"
		-v "${WORKDIR}/data/podcast:/home/appu/podcast"
	)
	# Production and stub paths both need the documented profile when the
	# caller set AWS_PROFILE. Leave it unset so [default] in the mounted
	# credentials file still works.
	if [ -n "${AWS_PROFILE:-}" ]; then
		docker_args+=(-e "AWS_PROFILE=${AWS_PROFILE}")
	fi
	if [ -n "${AWS_ENDPOINT_URL:-}" ]; then
		docker_args+=(
			--add-host=host.docker.internal:host-gateway
			-e "AWS_ENDPOINT_URL=${AWS_ENDPOINT_URL}"
			-e AWS_DEFAULT_REGION=eu-central-1
			-e AWS_EC2_METADATA_DISABLED=true
		)
		# The Action CI harness copies data/files/local-ca.pem after
		# epidator creates that directory. Wait briefly so Docker can
		# trust the local HTTPS fixtures.
		ca_file="${WORKDIR}/data/files/local-ca.pem"
		if [ ! -f "${ca_file}" ]; then
			waited=0
			while [ "${waited}" -lt 20 ] && [ ! -f "${ca_file}" ]; do
				sleep 0.05
				waited=$((waited + 1))
			done
		fi
		if [ -f "${ca_file}" ]; then
			docker_args+=(-e REQUESTS_CA_BUNDLE=/home/appu/files/local-ca.pem)
		fi
	fi
	docker_args+=("${image}")
	"${docker_args[@]}"
}

require_input episode "${INPUT_EPISODE:-}"
require_input feed "${INPUT_FEED:-}"
require_input feed-url "${INPUT_FEED_URL:-}"
require_input podcast-yaml "${INPUT_PODCAST_YAML:-}"
require_input drive-credentials "${INPUT_DRIVE_CREDENTIALS:-}"
require_input aws-credentials "${INPUT_AWS_CREDENTIALS:-}"
require_input appu-version "${INPUT_APPU_VERSION:-}"

CALLER_PWD="$(pwd)"
WORKDIR="$(resolve_working_directory "${INPUT_WORKING_DIRECTORY:-.}")"
PODCAST_YAML_PATH="$(resolve_existing_path "${INPUT_PODCAST_YAML}")"
DRIVE_CREDENTIALS_PATH="$(resolve_existing_path "${INPUT_DRIVE_CREDENTIALS}")"
AWS_CREDENTIALS_PATH="$(resolve_existing_path "${INPUT_AWS_CREDENTIALS}")"

cd "${WORKDIR}"

MASTER_NAME="${INPUT_EPISODE}.master.mp3"
if [ ! -f "${MASTER_NAME}" ]; then
	echo "missing ${MASTER_NAME} in ${WORKDIR}" >&2
	exit 1
fi

if [ "${INPUT_APPU_VERSION}" = "local" ]; then
	IMAGE_TAG="local"
	prepare_local_artifacts
else
	IMAGE_TAG="${INPUT_APPU_VERSION}"
	prepare_release_artifacts "${INPUT_APPU_VERSION}"
fi

export PODCAST_YAML="${PODCAST_YAML_PATH}"
export DRIVE_CREDENTIALS_FILE="${DRIVE_CREDENTIALS_PATH}"

./epidator "${MASTER_NAME}"
chmod 777 data/files data/podcast

run_publisher "ghcr.io/edyo/appu:${IMAGE_TAG}" "${AWS_CREDENTIALS_PATH}"

./feedupdater "${INPUT_FEED_URL}" "${INPUT_EPISODE}.yaml" > new_feed.xml
./uploader new_feed.xml "${INPUT_FEED}" "${INPUT_EPISODE}.yaml"
