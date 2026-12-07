#!/usr/bin/env bash
# Copyright 2026 Google LLC
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# Runs the whole verification automatically and prints PASS/FAIL per checklist item.
#
# Usage: scripts/verify.sh [--up] [--down] [--skip-workload] [--keep] [--no-wait]
#   --up             create the environment first (scripts/up.sh)
#   --down           delete the environment at the end (scripts/down.sh -y), also when checks fail
#   --skip-workload  reuse the last workload run instead of running workload.sh again
#   --keep           pass --keep to workload.sh (skip the cleanup phase)
#   --no-wait        do not wait for the logs to arrive (use when they already have)
# Environment variables (optional):
#   KHI_BIN=/path/to/khi     use this KHI binary instead of building one with PR #2/#3
#   KHI_BASE=origin/main     base of the KHI build
#   KHI_PR_BRANCHES="origin/claude/project-thread-1obf3n origin/claude/project-thread-n2abbh"
#   WAIT_TIMEOUT_MIN=45      how long to wait for Log Analytics and storage
#   AKS_E2E_SKIP_PR2=1       skip the PR #2 KHI runs (no Azure credential for KHI)
#
# Result: out/report.md (table of all checks) and out/go-test.log. Exit code 0 only when nothing failed.
source "$(dirname "$0")/common.sh"
require az jq kubectl git go

UP=false DOWN=false SKIP_WORKLOAD=false KEEP=false WAIT=true
for arg in "$@"; do
  case "${arg}" in
    --up) UP=true ;;
    --down) DOWN=true ;;
    --skip-workload) SKIP_WORKLOAD=true ;;
    --keep) KEEP=true ;;
    --no-wait) WAIT=false ;;
    *) sed -n '/^# Usage:/,/^# Result:/p' "$0"; exit 2 ;;
  esac
done
SCRIPTS="${E2E_DIR}/scripts"
REPO_ROOT="$(git -C "${E2E_DIR}" rev-parse --show-toplevel)"
WAIT_TIMEOUT_MIN="${WAIT_TIMEOUT_MIN:-45}"
KHI_BASE="${KHI_BASE:-origin/main}"
KHI_PR_BRANCHES="${KHI_PR_BRANCHES:-origin/claude/project-thread-1obf3n origin/claude/project-thread-n2abbh}"

step() { echo; log "##### $*"; }

arm_teardown() {
  if [[ "${DOWN}" == "true" ]]; then
    trap 'log "tearing down (--down)"; "${SCRIPTS}/down.sh" -y || warn "down.sh failed; delete the resource group yourself"' EXIT
  fi
}

# --- 1. environment and workload ------------------------------------------------
if [[ "${UP}" == "true" ]]; then
  step "1/6 creating the environment"
  # Arm the --down teardown only after up.sh accepts this attempt, so a rejected
  # attempt never deletes the environment that is already recorded.
  "${SCRIPTS}/up.sh" --preflight
  arm_teardown
  "${SCRIPTS}/up.sh"
else
  arm_teardown
fi
load_env

if [[ "${SKIP_WORKLOAD}" == "false" ]]; then
  step "2/6 running the sample workload"
  if [[ "${KEEP}" == "true" ]]; then "${SCRIPTS}/workload.sh" --keep; else "${SCRIPTS}/workload.sh"; fi
fi
[[ -f "${OUT_DIR}/workload-window.sh" ]] || die "no workload run recorded; run without --skip-workload"
# shellcheck source=/dev/null
source "${OUT_DIR}/workload-window.sh"

# --- 2. wait until the last phase is visible everywhere -------------------------
last_phase_start() {
  awk -F'\t' '/^# workload run started/ {n=0} /^p[0-9]/ {s=$2} END {print s}' "${TIMELINE_FILE}"
}

count_query() {
  # count_query <workspace-guid> <kql> -> number of rows matched (0 on error)
  az monitor log-analytics query --workspace "$1" --analytics-query "$2" -o json 2>/dev/null \
    | jq -r '.[0] | to_entries[] | select(.key != "TableName") | .value' 2>/dev/null | head -1 || echo 0
}

newest_blob_after() {
  # newest_blob_after <container> <RFC3339> -> "true" when a blob changed at or after the time
  local key="$1" container="$2" since="$3"
  az storage blob list --account-name "${SA}" --account-key "${key}" -c "${container}" \
      --query '[].properties.lastModified' -o json 2>/dev/null \
    | jq -r --arg since "${since}" '
        [ .[] | sub("\\.[0-9]+"; "") | sub("\\+00:00$"; "Z") | fromdateiso8601 ]
        | (max // 0) >= ($since | fromdateiso8601)' 2>/dev/null || echo false
}

if [[ "${WAIT}" == "true" ]]; then
  step "3/6 waiting for the logs (up to ${WAIT_TIMEOUT_MIN} min)"
  MARK="$(last_phase_start)"
  log "waiting for events of the last phase (started ${MARK}) in both workspaces and the storage account"
  RS_Q="AKSAuditAdmin | where TimeGenerated > datetime(${MARK}) - 10m | where StageReceivedTime >= datetime(${MARK}) and RequestUri has 'khi-e2e' | count"
  DIAG_Q="AzureDiagnostics | where TimeGenerated > datetime(${MARK}) - 10m | where Category == 'kube-audit-admin' and log_s has 'khi-e2e' | where todatetime(parse_json(log_s).stageTimestamp) >= datetime(${MARK}) | count"
  KEY="$(az storage account keys list -g "${RG}" -n "${SA}" --query '[0].value' -o tsv)"
  deadline=$(( $(date +%s) + WAIT_TIMEOUT_MIN * 60 ))
  rs_ok=false diag_ok=false blob_ok=false
  while true; do
    [[ "${rs_ok}" == "true" ]] || { [[ "$(count_query "${WS_RS_GUID}" "${RS_Q}")" =~ ^[1-9] ]] && rs_ok=true; }
    [[ "${diag_ok}" == "true" ]] || { [[ "$(count_query "${WS_DIAG_GUID}" "${DIAG_Q}")" =~ ^[1-9] ]] && diag_ok=true; }
    [[ "${blob_ok}" == "true" ]] || { [[ "$(newest_blob_after "${KEY}" insights-logs-kube-audit-admin "${MARK}")" == "true" ]] && blob_ok=true; }
    log "resource-specific=${rs_ok} AzureDiagnostics=${diag_ok} storage=${blob_ok}"
    if [[ "${rs_ok}" == "true" && "${diag_ok}" == "true" && "${blob_ok}" == "true" ]]; then
      log "all arrived; waiting 3 more minutes for stragglers"
      sleep 180
      break
    fi
    if (( $(date +%s) > deadline )); then
      warn "timed out; running the checks with what has arrived (missing data shows up as failures)"
      break
    fi
    sleep 60
  done
fi

# --- 3. queries and exports -----------------------------------------------------
step "4/6 running verification queries and exporting logs"
"${SCRIPTS}/collect.sh" check
"${SCRIPTS}/collect.sh" export

# --- 4. KHI with PR #2 / #3 -----------------------------------------------------
build_khi() {
  local src="${OUT_DIR}/khi-src"
  log "building KHI from ${KHI_BASE} + ${KHI_PR_BRANCHES}"
  git -C "${REPO_ROOT}" fetch --quiet origin
  if [[ -d "${src}" ]]; then
    git -C "${REPO_ROOT}" worktree remove --force "${src}" 2>/dev/null || rm -rf "${src}"
  fi
  git -C "${REPO_ROOT}" worktree prune
  git -C "${REPO_ROOT}" worktree add --quiet --detach "${src}" "${KHI_BASE}"
  local branch
  for branch in ${KHI_PR_BRANCHES}; do
    git -C "${src}" -c user.name=khi-e2e -c user.email=khi-e2e@example.invalid merge --quiet --no-edit "${branch}" \
      || die "failed to merge ${branch} into the KHI build tree (${src})"
  done
  (
    cd "${src}"
    go run ./scripts/backend-codegen/
    # Job mode does not serve the web UI, so a placeholder page is enough for the embed.
    mkdir -p pkg/server/dist/browser
    [[ -f pkg/server/dist/browser/index.html ]] || echo '<!doctype html><title>khi</title>' > pkg/server/dist/browser/index.html
    CGO_ENABLED=0 go build -o "${OUT_DIR}/khi-bin" ./cmd/kubernetes-history-inspector/
  )
  KHI_BIN="${OUT_DIR}/khi-bin"
}

step "5/6 preparing KHI"
if [[ -z "${KHI_BIN:-}" ]]; then
  build_khi
fi
log "KHI binary: ${KHI_BIN}"

# --- 5. automated checks --------------------------------------------------------
step "6/6 running the automated checks"
set +e
(
  cd "${REPO_ROOT}"
  AKS_E2E_OUT="${OUT_DIR}" KHI_BIN="${KHI_BIN}" \
    go test -tags aks_e2e ./test/aks-e2e/verify/ -count=1 -v -timeout 120m
) 2>&1 | tee "${OUT_DIR}/go-test.log"
status=${PIPESTATUS[0]}
set -e

echo
log "summary (details: ${OUT_DIR}/report.md, ${OUT_DIR}/go-test.log)"
grep -E '^    --- (PASS|FAIL|SKIP)' "${OUT_DIR}/go-test.log" | sed 's/^    //' || true
head -5 "${OUT_DIR}/report.md" 2>/dev/null | tail -1 || true
exit "${status}"
