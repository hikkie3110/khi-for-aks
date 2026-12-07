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

# Deletes everything up.sh created.
#
# Usage: scripts/down.sh [-y]
#   -y  do not ask for confirmation
source "$(dirname "$0")/common.sh"
require az

if [[ -f "${ENV_FILE}" ]]; then
  load_env
elif [[ -f "${TEARDOWN_FILE}" ]]; then
  # up.sh failed before writing env.sh: fall back to the names it recorded first.
  # shellcheck source=/dev/null
  source "${TEARDOWN_FILE}"
  select_recorded_subscription
  warn "env.sh not found; using ${TEARDOWN_FILE} (the deployment probably failed part-way)"
  if ! az group show -n "${RG}" >/dev/null 2>&1; then
    log "resource group ${RG} does not exist; nothing to delete"
    rm -f "${TEARDOWN_FILE}"
    exit 0
  fi
else
  die "neither ${ENV_FILE} nor ${TEARDOWN_FILE} exists; nothing recorded to delete"
fi
if [[ "${1:-}" != "-y" ]]; then
  echo "This permanently deletes resource group '${RG}' in subscription ${SUBSCRIPTION_ID} (cluster, workspaces ${WS_RS} / ${WS_DIAG}, storage account)."
  read -r -p "Type the resource group name to continue: " answer
  [[ "${answer}" == "${RG}" ]] || die "aborted"
fi

# Delete the workspaces permanently first. Without --force they are soft-deleted
# for 14 days and a re-created workspace with the same name gets the old logs back,
# which would mix old and new events in the next verification run.
for ws in "${WS_RS}" "${WS_DIAG}"; do
  log "deleting workspace ${ws} permanently"
  az monitor log-analytics workspace delete -g "${RG}" -n "${ws}" --force true --yes || warn "failed to delete ${ws} (continuing)"
done

log "deleting resource group ${RG} (takes several minutes; the MC_ node resource group goes with the cluster)"
az group delete -n "${RG}" --yes

az deployment sub delete --name "${DEPLOYMENT_NAME}" >/dev/null 2>&1 || true

NW_RG="NetworkWatcherRG"
if az group show -n "${NW_RG}" >/dev/null 2>&1; then
  warn "${NW_RG} exists. Azure may have created it automatically when the cluster's network was made. It is free, but delete it yourself if you do not use it elsewhere."
fi

rm -f "${OUT_DIR}/kubeconfig" "${TEARDOWN_FILE}"
if [[ -f "${ENV_FILE}" ]]; then
  mv "${ENV_FILE}" "${OUT_DIR}/env.deleted-$(date -u +%Y%m%d%H%M%S).sh"
fi
log "done. Exported logs stay in ${OUT_DIR}; delete them when no longer needed (they may contain secrets)."
