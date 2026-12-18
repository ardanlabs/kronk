#!/usr/bin/env bash
# Parse and model-check every TLA+ spec in this directory.
#
#   .tla/check.sh            # all runs
#   .tla/check.sh pool       # the runs of one spec directory
#   .tla/check.sh PoolEngine # runs whose config name starts with PoolEngine
#
# Needs Java 11 or later. The TLA+ tools jar is downloaded once, at a pinned
# release, and verified against a pinned checksum. Set TLA_TOOLS_DIR to choose
# where it is kept.
#
# Pin a numbered release. The v1.8.0 tag is a rolling pre-release whose jar is
# replaced on every upstream build, so its checksum does not stay valid.
set -euo pipefail

TLA_VERSION="v1.7.4"
TLA_SHA256="936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88"
TLA_URL="https://github.com/tlaplus/tlaplus/releases/download/${TLA_VERSION}/tla2tools.jar"

# One line per run: directory, module given to TLC, config file.
RUNS=(
  "pool MCPoolEngine PoolEngine.cfg"
  "pool MCPoolEngine PoolEngineLive.cfg"
  "admission MCAdmission Admission.cfg"
  "admission MCAdmission AdmissionLive.cfg"
  "imc MCIMCPublication IMCPublication.cfg"
  "imc MCIMCPublication IMCPublicationLive.cfg"
  "imcsystem MCIMCSystemPool IMCSystemPool.cfg"
  "imcsystem MCIMCSystemPool IMCSystemPoolLive.cfg"
  "batch MCBatchEngine BatchEngine.cfg"
  "batch MCBatchEngine BatchEngineLive.cfg"
  "batch MCBatchEngine BatchEngineLiveQueue.cfg"
  "batchseq MCBatchSeq BatchSeq.cfg"
  "batchseq MCBatchSeq BatchSeqLive.cfg"
  "bucky MCBucky Bucky.cfg"
  "bucky MCBucky BuckyLive.cfg"
  "bucky MCBuckyStream BuckyStream.cfg"
  "bucky MCBuckyStream BuckyStreamLive.cfg"
  "malina MCMalina Malina.cfg"
  "malina MCMalina MalinaLive.cfg"
)

root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
tools_dir="${TLA_TOOLS_DIR:-${XDG_CACHE_HOME:-$HOME/.cache}/kronk/tla/${TLA_VERSION}}"
jar="${tools_dir}/tla2tools.jar"
filter="${1:-}"

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d' ' -f1
  else
    shasum -a 256 "$1" | cut -d' ' -f1
  fi
}

if ! command -v java >/dev/null 2>&1; then
  echo "tla: java not found; install a JDK (11 or later)" >&2
  exit 1
fi

if [[ ! -f "${jar}" ]] || [[ "$(sha256 "${jar}")" != "${TLA_SHA256}" ]]; then
  mkdir -p "${tools_dir}"
  echo "tla: downloading tla2tools.jar ${TLA_VERSION}"
  curl -fsSL -o "${jar}.tmp" "${TLA_URL}"
  if [[ "$(sha256 "${jar}.tmp")" != "${TLA_SHA256}" ]]; then
    rm -f "${jar}.tmp"
    echo "tla: checksum mismatch for ${TLA_URL}" >&2
    exit 1
  fi
  mv "${jar}.tmp" "${jar}"
fi

# TLC writes its state files here, never into the repository.
work="$(mktemp -d)"
trap 'rm -r "${work}"' EXIT

failed=0
ran=0
for run in "${RUNS[@]}"; do
  read -r dir module cfg <<<"${run}"
  if [[ -n "${filter}" && "${dir}" != "${filter}" && "${cfg}" != "${filter}"* ]]; then
    continue
  fi
  ran=$((ran + 1))

  echo "::group::tla: ${dir}/${cfg}"
  if (cd "${root}/${dir}" &&
    java -cp "${jar}" tla2sany.SANY "${module}.tla" &&
    java -XX:+UseParallelGC -cp "${jar}" tlc2.TLC \
      -workers auto \
      -metadir "${work}/${cfg}" \
      -config "${cfg}" \
      "${module}"); then
    echo "::endgroup::"
    echo "tla: PASS ${dir}/${cfg}"
  else
    echo "::endgroup::"
    echo "tla: FAIL ${dir}/${cfg}"
    failed=1
  fi
done

if [[ "${ran}" -eq 0 ]]; then
  echo "tla: no run matches '${filter}'" >&2
  exit 1
fi

exit "${failed}"
