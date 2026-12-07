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

# Runs the verification queries and exports audit logs in every format the PRs read.
#
# Usage:
#   scripts/collect.sh check    # schema / value checks -> out/checks/*.json (+ printed tables)
#   scripts/collect.sh export   # files for KHI uploads  -> out/export/
#   scripts/collect.sh query <kql-file> [rs|diag] [TABLE] [CATEGORY]   # run one query
#   scripts/collect.sh all      # check + export
#
# Time window: by default from 5 minutes before the last workload.sh run to
# 15 minutes after it (or now). Override with FROM=... TO=... (RFC3339, UTC).
source "$(dirname "$0")/common.sh"
require az jq

load_env
if [[ -f "${OUT_DIR}/workload-window.sh" ]]; then
  # shellcheck source=/dev/null
  source "${OUT_DIR}/workload-window.sh"
fi

shift_time() {
  # shift_time <RFC3339> <+/-minutes>, GNU date or BSD date
  date -u -d "$1 $2 minutes" +%Y-%m-%dT%H:%M:%SZ 2>/dev/null \
    || date -u -j -v"$2"M -f %Y-%m-%dT%H:%M:%SZ "$1" +%Y-%m-%dT%H:%M:%SZ
}

if [[ -z "${FROM:-}" ]]; then
  [[ -n "${WORKLOAD_FROM:-}" ]] || die "no workload window found. Run scripts/workload.sh first, or set FROM and TO."
  FROM="$(shift_time "${WORKLOAD_FROM}" -5)"
fi
if [[ -z "${TO:-}" ]]; then
  if [[ -n "${WORKLOAD_TO:-}" ]]; then
    TO="$(shift_time "${WORKLOAD_TO}" +15)"
  else
    TO="$(now_utc)"
  fi
fi
CLUSTER_SUFFIX="/providers/microsoft.containerservice/managedclusters/$(printf '%s' "${AKS}" | tr '[:upper:]' '[:lower:]')"
CHECK_DIR="${OUT_DIR}/checks"
EXPORT_DIR="${OUT_DIR}/export"
mkdir -p "${CHECK_DIR}" "${EXPORT_DIR}"

az config set extension.use_dynamic_install=yes_without_prompt >/dev/null 2>&1 || true

# render_kql <file> [TABLE] [CATEGORY] -> KQL text with placeholders filled in.
render_kql() {
  sed -e "s|{FROM}|${FROM}|g" -e "s|{TO}|${TO}|g" \
      -e "s|{AKS_ID}|${AKS_ID}|g" -e "s|{CLUSTER_SUFFIX}|${CLUSTER_SUFFIX}|g" \
      -e "s|{DIAG_WS_GUID}|${WS_DIAG_GUID}|g" \
      -e "s|{TABLE}|${2:-AKSAuditAdmin}|g" -e "s|{CATEGORY}|${3:-kube-audit-admin}|g" \
      "$1" | grep -v '^[[:space:]]*//'
}

workspace_guid() {
  case "$1" in
    rs) echo "${WS_RS_GUID}" ;;
    diag) echo "${WS_DIAG_GUID}" ;;
    *) die "unknown workspace '$1' (rs or diag)" ;;
  esac
}

# run_cli <kql-file> <rs|diag> <out.json> [TABLE] [CATEGORY]
# Uses `az monitor log-analytics query` (rows as a JSON array of objects).
run_cli() {
  local file="$1" ws="$2" out="$3"
  local query
  query="$(render_kql "${E2E_DIR}/kql/${file}" "${4:-}" "${5:-}")"
  if az monitor log-analytics query --workspace "$(workspace_guid "${ws}")" \
       --analytics-query "${query}" -o json > "${out}" 2> "${out}.err"; then
    rm -f "${out}.err"
    return 0
  fi
  warn "query ${file} failed (see ${out}.err): $(head -c 400 "${out}.err" | tr '\n' ' ')"
  return 1
}

# run_rest <kql-file> <rs|diag> <out.json> [TABLE]
# Uses the Log Analytics query REST API (tables/columns/rows shape).
run_rest() {
  local file="$1" ws="$2" out="$3"
  local body="${out}.body.json"
  jq -n --arg q "$(render_kql "${E2E_DIR}/kql/${file}" "${4:-}")" '{query: $q}' > "${body}"
  if az rest --method post \
       --url "https://api.loganalytics.io/v1/workspaces/$(workspace_guid "${ws}")/query" \
       --resource "https://api.loganalytics.io" \
       --headers "Content-Type=application/json" \
       --body "@${body}" > "${out}" 2> "${out}.err"; then
    rm -f "${out}.err" "${body}"
    return 0
  fi
  warn "REST query ${file} failed (see ${out}.err)"
  return 1
}

print_table() {
  local file="$1"
  if [[ ! -s "${file}" ]] || [[ "$(jq 'length' "${file}")" == "0" ]]; then
    echo "  (no rows)"
    return
  fi
  jq -r '(.[0] | keys_unsorted | map(select(. != "TableName"))) as $k
         | ($k | @tsv), (.[] | [.[$k[]] | tostring | .[0:120]] | @tsv)' "${file}" \
    | if command -v column >/dev/null; then column -t -s $'\t'; else cat; fi \
    | sed 's/^/  /'
}

check() {
  local name="$1" file="$2" ws="$3" table="${4:-}" category="${5:-}"
  local out="${CHECK_DIR}/${name}.json"
  echo
  log "${name}  (${file} on ${ws}${table:+, ${table}}${category:+, ${category}})"
  if run_cli "${file}" "${ws}" "${out}" "${table}" "${category}"; then
    print_table "${out}"
  fi
}

TABLES=(AKSAuditAdmin)
DIAG_CATEGORIES=(kube-audit-admin)
if [[ "${ENABLE_KUBE_AUDIT}" == "true" ]]; then
  TABLES+=(AKSAudit)
  DIAG_CATEGORIES+=(kube-audit)
fi

cmd_check() {
  log "window ${FROM} .. ${TO}; cluster suffix ${CLUSTER_SUFFIX}"
  # Results of an earlier run must not stand in for a query that fails now.
  rm -f "${CHECK_DIR}"/*.json "${CHECK_DIR}"/*.err
  check usage-rs any-01-usage.kql rs
  check usage-diag any-01-usage.kql diag
  local t c
  for t in "${TABLES[@]}"; do
    check "schema-${t}" rs-01-schema.kql rs "${t}"
    check "dynamic-keys-${t}" rs-03-dynamic-keys.kql rs "${t}"
    check "stage-time-${t}" rs-04-stage-time.kql rs "${t}"
    check "verbs-${t}" rs-05-verbs.kql rs "${t}"
    check "resourceid-${t}" rs-06-resourceid.kql rs "${t}"
    check "too-big-${t}" rs-07-too-big.kql rs "${t}"
    check "workload-${t}" rs-08-workload.kql rs "${t}"
    run_cli rs-02-sample.kql rs "${CHECK_DIR}/sample-${t}.json" "${t}" \
      && log "raw sample rows of ${t}: ${CHECK_DIR}/sample-${t}.json"
    if run_cli rs-09-pr2-query.kql rs "${CHECK_DIR}/pr2-query-${t}.json" "${t}"; then
      log "PR #2 query on ${t}: $(jq 'length' "${CHECK_DIR}/pr2-query-${t}.json") rows, AuditLog parses as JSON in $(jq '[.[] | .AuditLog | fromjson? | select(.kind == "Event")] | length' "${CHECK_DIR}/pr2-query-${t}.json") rows"
    fi
  done
  check diag-categories diag-01-categories.kql diag
  check diag-log-s-health diag-02-log-s-health.kql diag
  check diag-big-objects diag-03-big-objects.kql diag
  for c in "${DIAG_CATEGORIES[@]}"; do
    if run_cli diag-09-pr2-query.kql diag "${CHECK_DIR}/pr2-query-AzureDiagnostics-${c}.json" "" "${c}"; then
      log "PR #2 query on AzureDiagnostics:${c}: $(jq 'length' "${CHECK_DIR}/pr2-query-AzureDiagnostics-${c}.json") rows"
    fi
  done
  check rs-vs-diag cross-01-rs-vs-diag.kql rs
  check rs-vs-diag-samples cross-02-mismatch-samples.kql rs
  echo
  log "results: ${CHECK_DIR}. Fill in the checklist (CHECKLIST.md) with these."
}

# jsonl_report <file>: the same checks as section 4 of the PR #1 guide.
jsonl_report() {
  local f="$1"
  local total valid khi
  total="$(wc -l < "${f}" | tr -d ' ')"
  # -R + fromjson? parses line by line, so one broken line does not abort the count.
  valid="$(jq -R -c 'fromjson? | select(type == "object")' "${f}" | wc -l | tr -d ' ')"
  khi="$(jq -R -c 'fromjson? | select(type == "object") | select(.stage == "ResponseComplete" and .kind == "Event" and .objectRef != null
                and (.verb | IN("get","list","watch") | not))' "${f}" | wc -l | tr -d ' ')"
  printf '  %-40s lines=%s valid_json=%s read_by_khi=%s\n' "$(basename "${f}")" "${total}" "${valid}" "${khi}"
}

cmd_export() {
  log "window ${FROM} .. ${TO}"
  local t
  # Exports of an earlier run must not stand in for a query that fails now.
  # Downloaded blobs stay (download-batch refreshes them); files derived from them are rebuilt.
  rm -f "${EXPORT_DIR}"/pr1-* "${EXPORT_DIR}"/pr3-* "${EXPORT_DIR}"/blobs-*.all.json

  # --- PR #1: JSONL files for the OSS upload mode, made exactly as the guide says.
  if run_cli pr1-route-a.kql rs "${EXPORT_DIR}/pr1-route-a.raw.json"; then
    jq -c '.[] | .line | if type == "string" then fromjson else . end' \
      "${EXPORT_DIR}/pr1-route-a.raw.json" > "${EXPORT_DIR}/pr1-route-a.jsonl"
  fi
  if run_cli pr1-route-b.kql diag "${EXPORT_DIR}/pr1-route-b.raw.json"; then
    jq -r '.[].log_s' "${EXPORT_DIR}/pr1-route-b.raw.json" > "${EXPORT_DIR}/pr1-route-b.jsonl"
    jq -c -R 'fromjson? // empty' "${EXPORT_DIR}/pr1-route-b.jsonl" > "${EXPORT_DIR}/pr1-route-b.clean.jsonl"
  fi

  # --- Storage account blobs (PR #1 route C and PR #3 archive format).
  local key container
  key="$(az storage account keys list -g "${RG}" -n "${SA}" --query '[0].value' -o tsv)"
  log "blob containers in ${SA}:"
  az storage container list --account-name "${SA}" --account-key "${key}" --query '[].name' -o tsv | sed 's/^/  /'
  for container in insights-logs-kube-audit-admin insights-logs-kube-audit; do
    if az storage container exists --account-name "${SA}" --account-key "${key}" -n "${container}" --query exists -o tsv | grep -q true; then
      mkdir -p "${EXPORT_DIR}/blobs/${container}"
      az storage blob download-batch --account-name "${SA}" --account-key "${key}" \
        --source "${container}" --destination "${EXPORT_DIR}/blobs/${container}" --overwrite true -o none
      log "downloaded $(find "${EXPORT_DIR}/blobs/${container}" -type f | wc -l | tr -d ' ') blobs from ${container}"
      find "${EXPORT_DIR}/blobs/${container}" -type f | sed "s|${EXPORT_DIR}/||" | head -5 | sed 's/^/    /'
    else
      warn "container ${container} not found yet (blobs can take a while to appear)"
    fi
  done
  if [[ -d "${EXPORT_DIR}/blobs/insights-logs-kube-audit-admin" ]]; then
    # Blobs hold whole hours (and earlier runs), while the other exports cover only
    # FROM..TO. Keep the raw blobs for the archive-format test, but limit the files
    # that are compared with the other exports to the same window (by stageTimestamp).
    find "${EXPORT_DIR}/blobs/insights-logs-kube-audit-admin" -name '*.json' -print0 | xargs -0 cat \
      > "${EXPORT_DIR}/blobs-kube-audit-admin.all.json"
    jq -R -c --arg from "${FROM}" --arg to "${TO}" '
        fromjson? | select(type == "object")
        | select(((.properties.log | fromjson? | .stageTimestamp) // .time // "") as $ts | $ts >= $from and $ts <= $to)' \
      "${EXPORT_DIR}/blobs-kube-audit-admin.all.json" > "${EXPORT_DIR}/pr3-blobs-kube-audit-admin.json"
    jq -c '.properties.log | fromjson? // empty' "${EXPORT_DIR}/pr3-blobs-kube-audit-admin.json" \
      > "${EXPORT_DIR}/pr1-route-c.jsonl" 2> "${EXPORT_DIR}/pr1-route-c.err" \
      || warn "route C jq failed: is each blob line a record with properties.log? see ${EXPORT_DIR}/pr1-route-c.err"
  fi

  # --- PR #3: raw rows in each shape the converter claims to read.
  for t in "${TABLES[@]}"; do
    run_cli pr3-table-rows.kql rs "${EXPORT_DIR}/pr3-${t}-cli.json" "${t}" || true
    run_rest pr3-table-rows.kql rs "${EXPORT_DIR}/pr3-${t}-rest.json" "${t}" || true
  done
  run_cli pr3-azurediagnostics-rows.kql diag "${EXPORT_DIR}/pr3-AzureDiagnostics-cli.json" || true

  echo
  log "PR #1 JSONL files (read_by_khi = lines the OSS upload mode will use):"
  local f
  for f in "${EXPORT_DIR}"/pr1-*.jsonl; do
    [[ -f "${f}" ]] && jsonl_report "${f}"
  done
  log "PR #3 files (rows):"
  for f in "${EXPORT_DIR}"/pr3-*-cli.json; do
    [[ -f "${f}" ]] && printf '  %-40s rows=%s\n' "$(basename "${f}")" "$(jq 'length' "${f}")"
  done
  for f in "${EXPORT_DIR}"/pr3-*-rest.json; do
    [[ -f "${f}" ]] && printf '  %-40s rows=%s\n' "$(basename "${f}")" "$(jq '[.tables[].rows | length] | add' "${f}")"
  done
  [[ -f "${EXPORT_DIR}/pr3-blobs-kube-audit-admin.json" ]] \
    && printf '  %-40s lines=%s\n' pr3-blobs-kube-audit-admin.json "$(wc -l < "${EXPORT_DIR}/pr3-blobs-kube-audit-admin.json" | tr -d ' ')"
  log "first blob line (check the record shape):"
  head -c 600 "${EXPORT_DIR}/blobs-kube-audit-admin.all.json" 2>/dev/null | sed 's/^/  /' || true
  echo
  warn "exported files contain request/response bodies, which can include secrets. Do not share them as-is."
}

case "${1:-}" in
  check) cmd_check ;;
  export) cmd_export ;;
  all) cmd_check; cmd_export ;;
  query)
    [[ -n "${2:-}" ]] || die "usage: collect.sh query <kql-file> [rs|diag] [TABLE] [CATEGORY]"
    out="${CHECK_DIR}/adhoc-$(basename "$2" .kql).json"
    run_cli "$(basename "$2")" "${3:-rs}" "${out}" "${4:-}" "${5:-}" && print_table "${out}" ;;
  *) sed -n '/^# Usage:/,/^# 15 minutes/p' "$0"; exit 1 ;;
esac
