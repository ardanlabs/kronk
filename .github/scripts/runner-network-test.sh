#!/usr/bin/env bash
# Offline: no Docker daemon, real supervisors or GitHub App credentials.
set -euo pipefail

runner="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../zarf/docker/runner" && pwd)"
tmp="$(mktemp -d "${TMPDIR:-/tmp}/runner-network.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT
PATH="$tmp:$(dirname "$BASH"):/usr/bin:/bin"
export CALLS="$tmp/calls" LOG_DIR="$tmp/log"
export GPU=off DOCKER=none IMAGE=test PREFIX=test COUNT=1 APP_ID=test APP_KEY=/dev/null
unset RUNNER_NETWORK_MTU NETWORK ACTUAL FAIL

cat > "$tmp/docker" <<'EOF'
#!/usr/bin/env bash
echo "${0##*/} $*" >> "$CALLS"
case "${0##*/} $1 $2" in
    'docker network ls')      [[ ${FAIL:-} != ls ]] || exit 1; echo "${NETWORK:-}" ;;
    'docker network inspect') [[ ${FAIL:-} != inspect && ${!#} == "${NETWORK:-}" ]] || exit 1; echo "${ACTUAL:-bridge:}" ;;
    'docker network create')  [[ ${FAIL:-} != create ]] ;;
    'pgrep -f '*) exit 1 ;;
    'setsid nohup '*) echo "runner MTU: ${RUNNER_NETWORK_MTU-unset}" >> "$CALLS" ;;
esac
EOF
chmod +x "$tmp/docker"
for cmd in pgrep pkill setsid; do ln -s docker "$tmp/$cmd"; done

probe=("$runner/supervise-runner.sh" test-1 --exec true)
reject() {
    : > "$CALLS"
    if "$@" > "$tmp/output" 2>&1; then
        echo "Unexpected success: $*" >&2
        exit 1
    fi
    if grep -Ev '^docker network (ls|inspect|create) ' "$CALLS" ||
        { [[ ${FAIL:-} != create ]] && grep '^docker network create ' "$CALLS"; }; then
        echo 'Unexpected side effects before rejection' >&2
        exit 1
    fi
}

"${probe[@]}"
grep -Fxq 'docker network create test-1-net' "$CALLS"
: > "$CALLS"
NETWORK=test-1-net "${probe[@]}"
[[ $(grep '^docker network ' "$CALLS") == 'docker network inspect test-1-net' ]]

export RUNNER_NETWORK_MTU=1280
: > "$CALLS"
DOCKER=rootless "${probe[@]}"
grep -Fxq 'docker network create --opt com.docker.network.driver.mtu=1280 test-1-net' "$CALLS"
grep -q '^docker run .*--network test-1-net ' "$CALLS"
grep -q '^docker run .*--network container:test-1-dind ' "$CALLS"
: > "$CALLS"
NETWORK=test-1-net ACTUAL=bridge:1280 "${probe[@]}"
[[ $(grep -c '^docker network create ' "$CALLS") == 0 ]]
grep -q '^docker run .*--network test-1-net ' "$CALLS"

for actual in bridge: bridge:1500 overlay:1280; do
    NETWORK=test-1-net ACTUAL=$actual reject "${probe[@]}"
    grep -q 'Drain test-1' "$tmp/output"
done
for bad in '' 01280 -1 1279 65536 1280b '1280+1' 999999999999999999999; do
    RUNNER_NETWORK_MTU=$bad reject "${probe[@]}"
    [[ ! -s "$CALLS" ]]
    grep -q RUNNER_NETWORK_MTU "$tmp/output"
done
FAIL='ls' reject "${probe[@]}"
NETWORK=test-1-net FAIL=inspect reject "${probe[@]}"
FAIL=create reject "${probe[@]}"

# A conflict in slot two must stop --recreate before it touches slot one.
COUNT=2 NETWORK=test-2-net reject "$runner/start-runners.sh" --recreate
grep -q 'Drain test-2' "$tmp/output"
RUNNER_NETWORK_MTU=65536 reject "$runner/start-runners.sh" --recreate
[[ ! -s "$CALLS" ]]
"$runner/start-runners.sh" > "$tmp/output"
grep -Fxq 'runner MTU: 1280' "$CALLS"
echo 'Runner bridge MTU tests passed'
