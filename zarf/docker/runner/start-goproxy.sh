#!/usr/bin/env bash
#
# Start a Go module proxy (Athens) for the runner fleets, as a container on a
# host every fleet host reaches over Tailscale: today the macOS host (OrbStack)
# that also runs Kronk and the Docker Hub pull-through cache the fleets'
# DIND_MIRROR points at. Like that cache it is published on the host's
# Tailscale address only, restarts with the Docker daemon, and keeps its data
# in a named volume. Works on Linux too. Idempotent; --recreate replaces the
# container and keeps the volume; --dry-run prints the docker commands instead
# of running them. Runs under macOS's bash 3.2.
#
#   DOCKER_CONTEXT=orbstack GOPROXY_LISTEN=<tailscale-ip>:3000 ./start-goproxy.sh
#
#   GOPROXY_LISTEN  address:port to publish on, an IPv4 address (required).
#                   Athens has no authentication: use the Tailscale address
#                   (`tailscale ip -4`), never 0.0.0.0.
#   GOPROXY_NAME    container name; the storage volume is <name>-data
#                   (default kronk-goproxy)
#   ATHENS_IMAGE    image, tag AND digest              (default pinned below)
#   GOPROXY_MEMORY  memory cap, docker size            (default 2g)
#   DOCKER_CONTEXT  the docker CLI's own: which daemon. On a Mac with both
#                   Docker Desktop and OrbStack installed, `docker context ls`
#                   shows which is current; OrbStack's is `orbstack`.
#
# A miss is fetched from proxy.golang.org, then direct (git in the image), and
# stored; sum.golang.org is proxied too, so the go command verifies through it.
# Listing (/@v/list, /@latest) falls back to stored versions when upstream
# fails (ATHENS_NETWORK_MODE=fallback). Athens never trims its storage: watch
# `docker system df -v`.
#
# Runners use it through start-runners.sh GOPROXY_URL=http://<address>:3000;
# their jobs get GOPROXY=<GOPROXY_URL>|https://proxy.golang.org,direct, so a
# down or failing proxy falls back to proxy.golang.org. Check it from a fleet
# host (and see GO CACHES AND MODULE PROXY in supervise-runner.sh for the
# check from inside a job and an image build):
#
#   curl -fsS http://<tailscale-ip>:3000/golang.org/x/text/@v/list
#
# Remove: docker rm -f kronk-goproxy (add `docker volume rm kronk-goproxy-data`
# to drop the stored modules).
set -euo pipefail

# gomods/athens v0.20.0 (github.com/gomods/athens/releases/tag/v0.20.0); the
# digest is the multi-arch index (linux/amd64, linux/arm64) Docker Hub serves
# for that tag.
default_image="gomods/athens:v0.20.0@sha256:3620ce7230c723bdeac51f112541a659bf44923416b02f69cabf981fd9c0324a"

NAME="${GOPROXY_NAME:-kronk-goproxy}"
IMAGE="${ATHENS_IMAGE:-$default_image}"
MEMORY="${GOPROXY_MEMORY:-2g}"
LISTEN="${GOPROXY_LISTEN:-}"

usage() {
    awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "$0"
}

RECREATE=false
DRY_RUN=false
for arg in "$@"; do
    case "$arg" in
        --recreate) RECREATE=true ;;
        --dry-run)  DRY_RUN=true ;;
        -h|--help)  usage; exit 0 ;;
        *)          echo "unknown flag: $arg (expected --recreate, --dry-run or --help)" >&2; exit 1 ;;
    esac
done

if [[ -z "$LISTEN" ]]; then
    echo "GOPROXY_LISTEN (address:port, e.g. the host's Tailscale IP:3000) is required" >&2
    exit 1
fi
if ! [[ "$LISTEN" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+:[0-9]+$ ]] || [[ "$LISTEN" == 0.0.0.0:* ]]; then
    echo "GOPROXY_LISTEN must be one IPv4 address and port, not 0.0.0.0, got: $LISTEN" >&2
    exit 1
fi
if [[ "$IMAGE" != *@sha256:* ]]; then
    echo "ATHENS_IMAGE must carry a digest (name:tag@sha256:...), got: $IMAGE" >&2
    exit 1
fi
if ! [[ "$MEMORY" =~ ^[0-9]+[bkmgBKMG]?$ ]]; then
    echo "GOPROXY_MEMORY must be a docker size such as 2g or 512m, got: $MEMORY" >&2
    exit 1
fi

# Runs a docker command quietly, or prints it under --dry-run.
run() {
    if [[ "$DRY_RUN" == true ]]; then
        printf '%q ' "$@"
        printf '\n'
        return 0
    fi
    "$@" >/dev/null
}

if [[ "$DRY_RUN" == true ]]; then
    if [[ "$RECREATE" == true ]]; then
        run docker rm -f "$NAME"
    fi
elif docker container inspect "$NAME" >/dev/null 2>&1; then
    if [[ "$RECREATE" == false ]]; then
        echo "$NAME exists, skipping (use --recreate to replace it)"
        exit 0
    fi
    run docker rm -f "$NAME"
fi

run docker volume create "${NAME}-data"

# --memory-swap equal to --memory: a capped proxy fails rather than swaps.
run docker run -d --name "$NAME" \
    --restart always \
    -p "${LISTEN}:3000" \
    --memory "$MEMORY" --memory-swap "$MEMORY" \
    -v "${NAME}-data:/var/lib/athens" \
    -e ATHENS_STORAGE_TYPE=disk \
    -e ATHENS_DISK_STORAGE_ROOT=/var/lib/athens \
    -e ATHENS_GO_BINARY_ENV_VARS='GOPROXY=https://proxy.golang.org,direct' \
    -e ATHENS_NETWORK_MODE=fallback \
    "$IMAGE"

if [[ "$DRY_RUN" == false ]]; then
    echo "started $NAME ($IMAGE) on http://${LISTEN}, storage ${NAME}-data"
    echo "check: curl -fsS http://${LISTEN}/golang.org/x/text/@v/list"
fi
