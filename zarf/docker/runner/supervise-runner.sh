#!/usr/bin/env bash
#
# Supervise ONE runner: mint a JIT config, run one job in a throwaway
# container, repeat. Started by start-runners.sh; not usually run by hand.
#
#   IMAGE=kronk-runner:vulkan LABELS=gpu,vulkan APP_ID=... \
#       APP_KEY=~/key.pem ./supervise-runner.sh kronk-linux-gpu-1
#
# The name is positional so `pgrep -f "supervise-runner.sh <name>"` finds the
# loop for one runner; everything else comes from the environment.
#
# `--exec CMD...` after the name starts the containers exactly as for a job but
# runs CMD in place of the runner, then tears everything down. It needs no
# App key or labels. Give it a name no live runner uses, or it replaces that
# runner's containers:
#
#   IMAGE=kronk-runner:vulkan ./supervise-runner.sh kronk-check --exec \
#       bash -c 'docker run --rm hello-world'
#
# With MEMORY_SCOPE=slice it also needs SLICE, a slice install-slices.sh wrote
# (docker would create a missing one with no limits).
# RUNNER_NETWORK_MTU applies to the outer bridge, including with --exec and
# DOCKER=none. It does not configure the host or the job's Docker daemon.
#
# WHY A LOOP AND NOT --restart=always
#
# A JIT config is single-use, so a restarted container cannot re-register with
# the config it was given. Something outside the container has to mint a fresh
# one per job, and that something is this loop. What it buys:
#
#   - the App private key stays on the host. The container gets a config for
#     one named runner, good for one job, already consumed by the time the job
#     starts, so a job that reads its own environment learns nothing reusable.
#   - the container is --rm, so a job's writable layer does not reach the next
#     job. Only the named cache volumes persist, and _diag is one of them.
#
# The cost is that nothing restarts these after a reboot; --restart=always used
# to cover that. start-runners.sh documents the crontab lines that do.
#
# DOCKER IN JOBS
#
# Unless DOCKER=none, each job gets a Docker daemon of its own: a sidecar named
# <name>-dind, started before the runner and removed with it. The runner shares
# the sidecar's network namespace and reaches the daemon at
# tcp://127.0.0.1:2375 (DOCKER_HOST), which nothing outside that namespace can
# reach. Published ports bind 127.0.0.1 by default (dockerd --ip), so a port a
# job publishes (`docker run -p 8080:80`, testcontainers) is reachable from the
# job at 127.0.0.1, testcontainers needs no host override, and no other runner
# can reach it. Each runner also has a bridge network of its own, so runners
# cannot reach each other at all. /_work is a volume mounted in both
# containers, so a workspace path given to `docker run -v` resolves in the
# daemon as it does in the job.
#
# /_work is a per-job volume, removed at job end with both containers. The
# daemon's storage (<name>-dind-data) follows DIND_STORAGE:
#
#   job, the default — a per-job volume too, so a job's containers, networks,
#       images and build cache do not reach the next job or any other runner.
#   runner — the volume outlives the job. Each job starts with every
#       container, volume, network and image the previous job left removed,
#       but the BUILD CACHE KEPT: BuildKit layers and cache mounts (Go module
#       and build caches, npm) carry over to every later job on this runner,
#       never to another runner. That is a poisoning path: a job can write
#       layers or cache-mount contents that later builds on this runner reuse
#       without re-running the step. Same trust class as the per-runner Go
#       cache volumes; see the review rule below. A daemon that does not
#       start on a kept volume (a job killed mid-write) loses it: the next
#       start is cold rather than failing forever.
#
# DIND_CONFIG, a daemon.json on the host (absolute path), is mounted read-only
# and passed with --config-file; dind-daemon.json beside this file caps the
# build cache (builder.gc). Use it with DIND_STORAGE=runner, which otherwise
# grows to dockerd's default limit.
#
# Images are pulled fresh per job:
# from DIND_MIRROR, a Docker Hub pull-through cache, when set (dockerd falls back
# to Docker Hub when the mirror fails); an http:// mirror is also marked insecure,
# which dockerd requires for plain HTTP.
# Neither container mounts the host's Docker socket or any host path holding
# the App key, so `docker ps` in a job lists only that job's containers.
#
# DOCKER=rootless, the default, is docker:dind-rootless, NOT privileged. The
# daemon runs as an unprivileged user (uid 1000, no capabilities), and root in
# the job's containers is a subordinate uid on the host. The sidecar needs:
#
#   seccomp, apparmor and systempaths unconfined  — rootlesskit creates user,
#       mount and network namespaces and mounts /proc in them, which the
#       default profiles and masked /proc paths forbid
#   label=disable  — SELinux labelling would deny the same mounts
#   /dev/net/tun   — slirp4netns, the daemon's network
#   /sys bound rw  — a fresh sysfs mount (buildx's docker-container driver,
#       nested --privileged) is refused under a read-only /sys. Without
#       capabilities the sidecar still cannot write sysfs.
#
# Two limits follow: a container the job starts cannot WRITE to a bind-mounted
# workspace directory (it is root's, and container root is not), so copy
# results out with `docker cp` or `docker build --output`, or chmod the
# directory first; and nested --memory/--cpus are ignored (the sidecar's cap,
# or the runner's slice, still holds).
#
# DOCKER=privileged is docker:dind with --privileged and has neither limit. It
# is host-root-equivalent for a job that sets out to escape: it can start a
# privileged container of its own and mount the host's disks, the App key
# included. Use it only on a host where every job is trusted to that degree.
#
# Either way the sidecar runs code from the job, and that is acceptable only
# because the kronk group's runners take reviewed same-repo code: linux.yml
# sends fork PRs to ubuntu-latest and runs one here only when a maintainer
# dispatches its reviewed SHA. A workflow that lets unreviewed code reach a
# self-hosted runner breaks that, with or without Docker.
#
# DOCKER=none runs the runner alone: no sidecar, no extra privileges.
#
# HOW A JOB ENDS
#
# A JIT runner exits when its job finishes; the loop then removes the sidecar
# and the per-job volumes (<name>-dind-data only with DIND_STORAGE=job), and
# mints the next config. Between jobs there is a runner up and listening, so
# `docker ps` looks the same as it did before.
#
# GO CACHES AND MODULE PROXY
#
# The runner's Go module cache (/root/go/pkg/mod) and build cache
# (/root/.cache/go-build) are this runner's volumes unless start-runners.sh
# GO_CACHE_SCOPE shares them across the fleet: GOMOD_VOLUME is then mounted
# over /root/go/pkg/mod (GOPATH/bin stays this runner's) and GOCACHE_VOLUME
# replaces <name>-gocache. Go locks both for concurrent use. With either one
# shared the job sees KRONK_RUNNER_SHARED_GO_CACHE (mod or fleet), and must not
# run `go clean -modcache` (or -cache): that empties it for every runner of
# the fleet mid-build. setup-kronk refuses to.
#
# GOPROXY_URL, a Go module proxy (start-goproxy.sh), becomes the job's
#   GOPROXY=<GOPROXY_URL>|https://proxy.golang.org,direct
# so any error from it (down, refused, timeout, 5xx) falls back to
# proxy.golang.org. Image builds see it only where the job passes
# --build-arg GOPROXY; whether a RUN step inside the rootless daemon reaches
# GOPROXY_URL is unverified. Check with --exec:
#
#   GOPROXY_URL=http://<host>:3000 IMAGE=kronk-runner:vulkan GPU=off \
#       ./supervise-runner.sh kronk-proxy-check --exec bash -c '
#       curl -fsS "${GOPROXY%%|*}/golang.org/x/text/@v/list" &&
#       printf "FROM golang:alpine\nARG GOPROXY\nRUN wget -qO- \"\${GOPROXY%%%%|*}/golang.org/x/text/@v/list\"\n" |
#           docker build --no-cache --progress=plain --build-arg GOPROXY -'
#
# The first command is the job side, the second a build step.

set -euo pipefail

NAME="${1:?the runner name is required}"
shift
net="${NAME}-net"

if [[ -n "${RUNNER_NETWORK_MTU+set}" || "${1:-}" == --check-network ]]; then
    if ! [[ "${RUNNER_NETWORK_MTU-}" =~ ^[1-9][0-9]{3,4}$ ]] ||
        (( RUNNER_NETWORK_MTU < 1280 || RUNNER_NETWORK_MTU > 65535 )); then
        echo "RUNNER_NETWORK_MTU must be a decimal integer from 1280 to 65535 without leading zeros" >&2
        exit 1
    fi
fi

# A bridge per runner isolates jobs from each other's ports. With an explicit
# MTU, distinguish a missing network from a failed inspection. Docker does not
# report an effective MTU for a bridge created without the driver option.
ensure_mtu_bridge() {
    local networks actual
    networks="$(docker network ls --format '{{.Name}}')" || return 1
    if ! grep -Fxq -- "$net" <<<"$networks"; then
        if [[ "$1" == create ]]; then
            docker network create --opt "com.docker.network.driver.mtu=$RUNNER_NETWORK_MTU" "$net" >/dev/null || return 1
        fi
        return 0
    fi

    actual="$(docker network inspect -f '{{.Driver}}:{{index .Options "com.docker.network.driver.mtu"}}' "$net")" || return 1
    if [[ "$actual" != "bridge:$RUNNER_NETWORK_MTU" ]]; then
        echo "$net has driver:MTU '$actual' (blank MTU is unspecified), want bridge:$RUNNER_NETWORK_MTU" >&2
        echo "Drain $NAME, stop its supervisor and verify no attachments before 'docker network rm $net', then restart." >&2
        return 1
    fi
}

# Read-only preflight for start-runners.sh, before it replaces any runners.
if [[ "${1:-}" == --check-network ]]; then
    ensure_mtu_bridge check
    exit 0
fi

EXEC=false
case "${1:-}" in
    --exec) EXEC=true; shift; (( $# > 0 )) || { echo "--exec needs a command" >&2; exit 1; } ;;
    "")     ;;
    *)      echo "unknown argument: $1 (expected --exec CMD...)" >&2; exit 1 ;;
esac

IMAGE="${IMAGE:?IMAGE is required}"
if [[ "$EXEC" == false ]]; then
    LABELS="${LABELS:?LABELS is required}"
    APP_ID="${APP_ID:?APP_ID is required}"
    APP_KEY="${APP_KEY:?APP_KEY is required}"
fi
ORG="${ORG:-ardanlabs}"
GROUP="${GROUP:-kronk}"
MEMORY="${MEMORY-20g}"
DIND_MEMORY="${DIND_MEMORY-$MEMORY}"
GPU="${GPU:-on}"
DOCKER="${DOCKER:-rootless}"

case "$DOCKER" in
    rootless)   DIND_IMAGE="${DIND_IMAGE:-docker:29-dind-rootless}" ;;
    privileged) DIND_IMAGE="${DIND_IMAGE:-docker:29-dind}" ;;
    none)       ;;
    *)          echo "DOCKER must be rootless, privileged or none, got: $DOCKER" >&2; exit 1 ;;
esac

DIND_STORAGE="${DIND_STORAGE:-job}"
DIND_CONFIG="${DIND_CONFIG:-}"
case "$DIND_STORAGE" in
    job|runner) ;;
    *) echo "DIND_STORAGE must be job or runner, got: $DIND_STORAGE" >&2; exit 1 ;;
esac

GOMOD_VOLUME="${GOMOD_VOLUME:-}"
GOCACHE_VOLUME="${GOCACHE_VOLUME:-}"
GOPROXY_URL="${GOPROXY_URL:-}"

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

MEMORY_SCOPE="${MEMORY_SCOPE:-container}"

# MEMORY_SCOPE=container: both flags carry the same value so the cap is a
# ceiling: --memory on its own leaves --memory-swap at twice the limit, and
# swapping a 16 GiB test into this host's 8 GiB of swap is slower than failing
# it. start-runners.sh validates. The sidecar is capped on its own by
# DIND_MEMORY (default MEMORY): the job's containers are charged to it, not to
# the runner.
#
# MEMORY_SCOPE=slice: neither container is capped; both start in SLICE, whose
# limits install-slices.sh set and start-runners.sh checked. MEMORY and
# DIND_MEMORY are not read.
mem_args=()
dind_mem_args=()
case "$MEMORY_SCOPE" in
    container)
        if [[ -n "$MEMORY" && "$MEMORY" != "0" ]]; then
            mem_args=(--memory "$MEMORY" --memory-swap "$MEMORY")
        fi
        if [[ -n "$DIND_MEMORY" && "$DIND_MEMORY" != "0" ]]; then
            dind_mem_args=(--memory "$DIND_MEMORY" --memory-swap "$DIND_MEMORY")
        fi ;;
    slice)
        mem_args=(--cgroup-parent "${SLICE:?SLICE is required with MEMORY_SCOPE=slice}")
        dind_mem_args=("${mem_args[@]}") ;;
    *)
        echo "MEMORY_SCOPE must be container or slice, got: $MEMORY_SCOPE" >&2
        exit 1 ;;
esac

# GPU=off (a host without /dev/dri, such as WSL2) passes no devices or groups.
# start-runners.sh resolves GPU=auto and the GIDs before starting this loop.
gpu_args=()
if [[ "$GPU" == on ]]; then
    gpu_args=(--device /dev/dri
        --group-add "${VIDEO_GID:?VIDEO_GID is required with GPU=on}"
        --group-add "${RENDER_GID:?RENDER_GID is required with GPU=on}")
    if [[ -e /dev/kfd ]]; then
        gpu_args+=(--device /dev/kfd)
    fi
fi

dind="${NAME}-dind"
net_args=(--network "$net")
if [[ "$DOCKER" != none ]]; then
    net_args=(--network "container:$dind"
        -v "${NAME}-work:/_work"
        -e DOCKER_HOST=tcp://127.0.0.1:2375)
fi

# The daemon also listens on the default unix socket inside its own namespace,
# for containers that mount it (container actions, testcontainers' reaper).
daemon_args=(--host=unix:///var/run/docker.sock
    --host=tcp://127.0.0.1:2375 --tls=false --ip=127.0.0.1)
if [[ -n "${DIND_MIRROR:-}" ]]; then
    daemon_args+=(--registry-mirror="$DIND_MIRROR")
    if [[ "$DIND_MIRROR" == http://* ]]; then
        daemon_args+=(--insecure-registry="${DIND_MIRROR#http://}")
    fi
fi
dind_config_args=()
if [[ -n "$DIND_CONFIG" ]]; then
    daemon_args+=(--config-file=/etc/kronk-dind/daemon.json)
    dind_config_args=(-v "$DIND_CONFIG:/etc/kronk-dind/daemon.json:ro")
fi
dind_args=()
case "$DOCKER" in
    rootless)
        dind_args=(--security-opt seccomp=unconfined
            --security-opt apparmor=unconfined
            --security-opt systempaths=unconfined
            --security-opt label=disable
            --device /dev/net/tun
            -v /sys:/sys
            -e DOCKERD_ROOTLESS_ROOTLESSKIT_FLAGS="-p 127.0.0.1:2375:2375/tcp"
            # dockerd picks published ports from 32768-60999 in rootlesskit's
            # namespace; rootlesskit binds them here, where the job's client
            # sockets live. Disjoint ranges, or a bind fails "address already
            # in use".
            --sysctl net.ipv4.ip_local_port_range="61000 65535"
            -v "${NAME}-dind-data:/home/rootless/.local/share/docker")
        daemon_args+=(--host=unix:///run/user/1000/docker.sock) ;;
    privileged)
        dind_args=(--privileged
            -v "${NAME}-dind-data:/var/lib/docker") ;;
esac

# The containers belong to dockerd, not to this loop, so killing the loop
# leaves them running, and the runner still taking jobs, unless they are
# removed here. A SIGKILL skips this; see UNDER SYSTEMD in start-runners.sh.
# Removing the sidecar kills every container the job started, since they all
# live inside it. -v also removes the anonymous volume the dind images declare
# for /var/lib/docker, which would otherwise leak one per job. The named
# <name>-dind-data is not anonymous: -v leaves it, and DIND_STORAGE decides.
cleanup() {
    docker rm -f -v "$NAME" "$dind" >/dev/null 2>&1 || true
    docker volume rm -f "${NAME}-work" >/dev/null 2>&1 || true
    if [[ "$DIND_STORAGE" == job ]]; then
        docker volume rm -f "${NAME}-dind-data" >/dev/null 2>&1 || true
    fi
}

# systemctl stop signals every process in the unit's cgroup, again and again
# until no new one appears, so the docker commands cleanup forks would get TERM
# too and die with the containers still running. An ignored signal stays
# ignored across exec, and SIGKILL still ends them at the unit's timeout.
on_term() {
    trap '' TERM INT
    cleanup
    exit 0
}
trap on_term TERM INT

# A sleep that a TERM interrupts, for the same reason as run_runner's wait.
pause() {
    sleep "$1" &
    wait "$!"
}

# DIND_STORAGE=runner: whatever the previous job left in the kept daemon goes
# before this one starts, except the build cache. Containers with a restart
# policy come back with the daemon, so they are removed here too.
#
# Fail closed: after the prune the daemon must hold nothing a job could leave
# for the next one (no container, volume, image or plugin, only the default
# networks, swarm inactive). Anything left makes this false, and prepare then
# drops the whole volume, build cache included: the next start is cold.
reset_daemon() {
    docker exec "$dind" sh -c '
        export DOCKER_HOST=tcp://127.0.0.1:2375
        docker swarm leave --force >/dev/null 2>&1 || true
        ids="$(docker ps -aq)"
        [ -z "$ids" ] || docker rm -f -v $ids
        plugins="$(docker plugin ls -q)"
        [ -z "$plugins" ] || docker plugin rm -f $plugins
        docker volume prune -af
        docker network prune -f
        docker image prune -af

        left=""
        [ -z "$(docker ps -aq)" ] || left="$left containers"
        [ -z "$(docker volume ls -q)" ] || left="$left volumes"
        [ -z "$(docker image ls -aq)" ] || left="$left images"
        [ -z "$(docker plugin ls -q)" ] || left="$left plugins"
        [ -z "$(docker network ls -q --filter type=custom)" ] || left="$left networks"
        [ "$(docker info --format "{{.Swarm.LocalNodeState}}")" = inactive ] || left="$left swarm"
        if [ -n "$left" ]; then
            echo "kept state not empty after reset:$left" >&2
            exit 1
        fi
    ' >/dev/null
}

# Bash 3.2 with nounset needs the ${args[@]+"${args[@]}"} guard for empty
# argument arrays here and in run_runner.
# A fresh daemon takes a few seconds, and a job must not see it half-started.
start_dind() {
    docker run -d --rm \
        --name "$dind" \
        --network "$net" \
        ${dind_mem_args[@]+"${dind_mem_args[@]}"} \
        "${dind_args[@]}" \
        ${dind_config_args[@]+"${dind_config_args[@]}"} \
        -v "${NAME}-work:/_work" \
        "$DIND_IMAGE" \
        dockerd "${daemon_args[@]}" >/dev/null || return 1

    for (( t = 0; t < 60; t++ )); do
        if docker exec "$dind" docker -H tcp://127.0.0.1:2375 version >/dev/null 2>&1; then
            if [[ "$DIND_STORAGE" == runner ]] && ! reset_daemon; then
                echo "$(date -Is) $NAME: could not reset $dind's kept state" >&2
                return 1
            fi
            return 0
        fi
        sleep 1
    done
    echo "$(date -Is) $NAME: $dind did not answer within 60s" >&2
    docker logs --tail 20 "$dind" >&2 || true
    return 1
}

# Starts whatever the job needs beside the runner; false if it could not.
prepare() {
    if [[ -n "${RUNNER_NETWORK_MTU+set}" ]]; then
        # Let the loop retry Docker failures. --exec must exit before cleanup.
        if ! ensure_mtu_bridge create; then
            [[ "$EXEC" == true ]] && exit 1
            return 1
        fi
        cleanup
    else
        cleanup
        docker network inspect "$net" >/dev/null 2>&1 ||
            docker network create "$net" >/dev/null || return 1
    fi
    if [[ "$DOCKER" != none ]] && ! start_dind; then
        # A kept data root can be what stops the daemon (a job SIGKILLed
        # mid-write); the retry starts cold instead of failing forever.
        if [[ "$DIND_STORAGE" == runner ]]; then
            echo "$(date -Is) $NAME: dropping ${NAME}-dind-data, next start is cold" >&2
            docker rm -f -v "$dind" >/dev/null 2>&1 || true
            docker volume rm -f "${NAME}-dind-data" >/dev/null 2>&1 || true
        fi
        return 1
    fi
}

# The image's own entrypoint is bypassed: it registers with config.sh and a
# registration token, which is the flow the App key existed for. run.sh
# --jitconfig needs no token, and the group, labels and work folder (/_work,
# mint-jitconfig.sh's default) are already inside the config.
#
# RUNNER_ALLOW_RUNASROOT: run.sh refuses to start as root without it, and
# this image runs as root.
#
# In the background with a wait, because bash runs a trap only once the
# foreground command returns, and docker run passes TERM to the container
# instead of exiting. A wait returns as the signal arrives, so stopping the
# loop (pkill, systemctl stop) removes the containers at once and the runner
# goes offline, rather than the loop being killed with them still running.
#
# The fleet's Go caches, when shared, and GOPROXY_URL: see GO CACHES AND MODULE
# PROXY above. Neither adds anything to the job when unset.
run_runner() {
    local entrypoint="$1"
    shift
    local go_args=() shared=""
    if [[ -n "$GOMOD_VOLUME" ]]; then
        go_args+=(-v "$GOMOD_VOLUME:/root/go/pkg/mod")
        shared=mod
    fi
    if [[ -n "$GOCACHE_VOLUME" ]]; then
        shared=fleet
    fi
    if [[ -n "$shared" ]]; then
        go_args+=(-e "KRONK_RUNNER_SHARED_GO_CACHE=$shared")
    fi
    if [[ -n "$GOPROXY_URL" ]]; then
        go_args+=(-e "GOPROXY=${GOPROXY_URL}|https://proxy.golang.org,direct")
    fi
    docker run --rm \
        --name "$NAME" \
        ${mem_args[@]+"${mem_args[@]}"} \
        ${gpu_args[@]+"${gpu_args[@]}"} \
        "${net_args[@]}" \
        --security-opt seccomp=unconfined \
        -v "${NAME}-kronk:/root/.kronk" \
        -v "${NAME}-go:/root/go" \
        -v "${GOCACHE_VOLUME:-${NAME}-gocache}:/root/.cache/go-build" \
        -v "${NAME}-toolcache:/opt/hostedtoolcache" \
        -v "${NAME}-diag:/actions-runner/_diag" \
        ${go_args[@]+"${go_args[@]}"} \
        -e RUNNER_ALLOW_RUNASROOT=1 \
        --entrypoint "$entrypoint" \
        "$IMAGE" "$@" &
    wait "$!"
}

if [[ "$EXEC" == true ]]; then
    rc=0
    if prepare; then
        run_runner "$@" || rc=$?
    else
        rc=1
    fi
    cleanup
    exit "$rc"
fi

while true; do
    # Before minting, so a sidecar that cannot start does not burn a config.
    if ! prepare; then
        echo "$(date -Is) $NAME: could not start $dind, retrying in 60s" >&2
        pause 60
        continue
    fi

    if ! jit="$(NAME="$NAME" LABELS="$LABELS" ORG="$ORG" GROUP="$GROUP" \
        APP_ID="$APP_ID" APP_KEY="$APP_KEY" "$here/mint-jitconfig.sh")"; then
        echo "$(date -Is) $NAME: could not mint a JIT config, retrying in 60s" >&2
        pause 60
        continue
    fi

    rc=0
    run_runner /actions-runner/run.sh --jitconfig "$jit" || rc=$?

    # At job end, not at the next start: whatever the job left running in its
    # daemon goes now.
    cleanup

    # A job that fails is a normal exit here. A container that cannot start at
    # all would otherwise spin, burning JIT configs.
    if (( rc != 0 )); then
        echo "$(date -Is) $NAME: container exited $rc, next job in 15s" >&2
        pause 15
    fi
done
