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

# Shared settings for the AKS verification scripts. Sourced, not executed.
set -euo pipefail

E2E_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_DIR="${E2E_DIR}/out"
ENV_FILE="${OUT_DIR}/env.sh"
TIMELINE_FILE="${OUT_DIR}/workload-timeline.tsv"
mkdir -p "${OUT_DIR}"

log() { printf '\033[1;34m[%s]\033[0m %s\n' "$(date -u +%H:%M:%SZ)" "$*" >&2; }
warn() { printf '\033[1;33m[WARN]\033[0m %s\n' "$*" >&2; }
die() { printf '\033[1;31m[ERROR]\033[0m %s\n' "$*" >&2; exit 1; }

require() {
  local missing=()
  for cmd in "$@"; do
    command -v "${cmd}" >/dev/null 2>&1 || missing+=("${cmd}")
  done
  if [[ ${#missing[@]} -gt 0 ]]; then
    die "missing commands: ${missing[*]}"
  fi
}

TEARDOWN_FILE="${OUT_DIR}/teardown.sh"

# Selects the subscription recorded by up.sh, so that name-based commands
# (queries, exports, deletion) never hit a same-named resource in another subscription.
select_recorded_subscription() {
  [[ -n "${SUBSCRIPTION_ID:-}" ]] || die "SUBSCRIPTION_ID is not recorded; refusing to continue"
  if command -v az >/dev/null 2>&1; then
    az account set --subscription "${SUBSCRIPTION_ID}" \
      || die "cannot select subscription ${SUBSCRIPTION_ID} recorded by up.sh (run 'az login' with an account that has access)"
  fi
}

# Loads the values written by up.sh (resource group, workspace GUIDs, ...).
load_env() {
  [[ -f "${ENV_FILE}" ]] || die "${ENV_FILE} not found. Run scripts/up.sh first."
  # shellcheck source=/dev/null
  source "${ENV_FILE}"
  export KUBECONFIG="${OUT_DIR}/kubeconfig"
  select_recorded_subscription
}

now_utc() { date -u +%Y-%m-%dT%H:%M:%SZ; }
