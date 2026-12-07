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

# Runs a scripted sample workload that produces varied kube-apiserver audit events,
# and records when each phase ran in out/workload-timeline.tsv.
#
# Usage: scripts/workload.sh [--keep]
#   --keep   skip the final cleanup phase (namespace deletion), so the
#            resources stay and you can run the script again later.
# Environment variables (optional):
#   PAUSE=30                    seconds to wait between phases (separates them on the timeline)
#   WEB_IMAGE_V1=nginx:1.27-alpine  WEB_IMAGE_V2=nginx:1.28-alpine
#   BUSYBOX_IMAGE=busybox:1.36
#   BAD_IMAGE=mcr.microsoft.com/khi-e2e/does-not-exist:0.0.0
source "$(dirname "$0")/common.sh"
require kubectl sed head base64 tr

load_env
KEEP=false
[[ "${1:-}" == "--keep" ]] && KEEP=true
PAUSE="${PAUSE:-30}"
WEB_IMAGE_V1="${WEB_IMAGE_V1:-nginx:1.27-alpine}"
WEB_IMAGE_V2="${WEB_IMAGE_V2:-nginx:1.28-alpine}"
BUSYBOX_IMAGE="${BUSYBOX_IMAGE:-busybox:1.36}"
BAD_IMAGE="${BAD_IMAGE:-mcr.microsoft.com/khi-e2e/does-not-exist:0.0.0}"
NS=khi-e2e
M="${E2E_DIR}/manifests"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "${TMP_DIR}"' EXIT

render() {
  sed -e "s|__WEB_IMAGE__|${WEB_IMAGE_V1}|g" \
      -e "s|__BUSYBOX_IMAGE__|${BUSYBOX_IMAGE}|g" \
      -e "s|__BAD_IMAGE__|${BAD_IMAGE}|g" "$1"
}

# Runs a command that is expected to fail, and shows the error without stopping.
expect_fail() {
  if "$@" 2>"${TMP_DIR}/err"; then
    warn "expected a failure but it succeeded: $*"
  else
    log "failed as expected: $(head -c 300 "${TMP_DIR}/err" | tr '\n' ' ')"
  fi
}

PHASE_NO=0
phase() {
  PHASE_NO=$((PHASE_NO + 1))
  local id
  id="$(printf 'p%02d' "${PHASE_NO}")"
  local name="$1"; shift
  local description="$1"; shift
  log "=== ${id} ${name}: ${description}"
  local start end
  start="$(now_utc)"
  "$@"
  end="$(now_utc)"
  printf '%s\t%s\t%s\t%s\t%s\n' "${id}" "${start}" "${end}" "${name}" "${description}" >> "${TIMELINE_FILE}"
  sleep "${PAUSE}"
}

p_setup() {
  kubectl apply -f "${M}/00-namespace.yaml"
}

p_deploy() {
  render "${M}/10-web.yaml" | kubectl apply -f -
  kubectl -n "${NS}" rollout status deploy/web --timeout=300s
}

p_scale() {
  kubectl -n "${NS}" scale deploy/web --replicas=5
  kubectl -n "${NS}" rollout status deploy/web --timeout=300s
  sleep 10
  kubectl -n "${NS}" scale deploy/web --replicas=2
  kubectl -n "${NS}" rollout status deploy/web --timeout=300s
}

p_config_change() {
  kubectl -n "${NS}" create configmap web-config \
    --from-literal=index.html='<h1>KHI AKS e2e - version 2</h1>' \
    --dry-run=client -o yaml | kubectl apply -f -
  kubectl -n "${NS}" rollout restart deploy/web
  kubectl -n "${NS}" rollout status deploy/web --timeout=300s
}

p_image_rollout() {
  kubectl -n "${NS}" set image deploy/web nginx="${WEB_IMAGE_V2}"
  kubectl -n "${NS}" rollout status deploy/web --timeout=300s
  sleep 10
  kubectl -n "${NS}" rollout undo deploy/web
  kubectl -n "${NS}" rollout status deploy/web --timeout=300s
}

p_patch_styles() {
  kubectl -n "${NS}" label deploy/web tier=frontend --overwrite
  kubectl -n "${NS}" annotate deploy/web khi.example.com/note="patched by workload.sh" --overwrite
  # Server-side apply produces a patch with application/apply-patch+yaml.
  cat <<YAML | kubectl apply --server-side --field-manager=khi-e2e -f -
apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
  namespace: ${NS}
  labels:
    owner: khi-e2e
YAML
}

p_custom_resource() {
  kubectl apply -f "${M}/20-crd.yaml"
  kubectl wait --for=condition=Established crd/widgets.e2e.khi.example.com --timeout=60s
  kubectl apply -f "${M}/21-widget.yaml"
  kubectl -n "${NS}" patch widget sample --type=merge -p '{"spec":{"color":"red","size":2}}'
  sleep 5
  kubectl -n "${NS}" delete widget sample
}

p_job() {
  render "${M}/30-job.yaml" | kubectl apply -f -
  kubectl -n "${NS}" wait --for=condition=complete job/hello --timeout=180s
}

p_secret() {
  # Secrets are often logged at Metadata level (no request/response bodies).
  # Delete first so that a rerun after --keep does not stop on AlreadyExists.
  kubectl -n "${NS}" delete secret app-secret --ignore-not-found --wait=true
  kubectl -n "${NS}" create secret generic app-secret --from-literal=password=initial
  kubectl -n "${NS}" create secret generic app-secret --from-literal=password=rotated \
    --dry-run=client -o yaml | kubectl replace -f -
}

p_large_configmaps() {
  # Payload sizes after base64: ~16KB, ~48KB, ~200KB, ~690KB. Used to see when AKS
  # writes "skipped-too-big-size-object" and whether AzureDiagnostics.log_s is cut.
  local size
  for size in 12000 36000 150000 520000; do
    kubectl -n "${NS}" delete configmap "big-${size}" --ignore-not-found --wait=true
    head -c "${size}" /dev/urandom | base64 | tr -d '\n' > "${TMP_DIR}/payload"
    kubectl -n "${NS}" create configmap "big-${size}" --from-file=data="${TMP_DIR}/payload"
    head -c "${size}" /dev/urandom | base64 | tr -d '\n' > "${TMP_DIR}/payload"
    kubectl -n "${NS}" create configmap "big-${size}" --from-file=data="${TMP_DIR}/payload" \
      --dry-run=client -o yaml | kubectl replace -f -
    sleep 2
  done
}

p_failures() {
  render "${M}/40-broken.yaml" | kubectl apply -f -
  log "waiting 90s for ImagePullBackOff / CrashLoopBackOff to show up"
  sleep 90
  kubectl -n "${NS}" get pods -o wide || true
  # 422 Unprocessable Entity
  expect_fail kubectl apply -f <(render "${M}/41-invalid.yaml")
  # 403 Forbidden (also fills ImpersonatedUser). A denied create targets the
  # collection and has no objectRef.name, so the admin creates forbidden-cm first
  # and the read-only account is then denied a patch on that named object.
  kubectl -n "${NS}" delete configmap forbidden-cm --ignore-not-found --wait=true
  kubectl -n "${NS}" create configmap forbidden-cm --from-literal=a=b
  expect_fail kubectl --as="system:serviceaccount:${NS}:readonly" -n "${NS}" \
    patch configmap forbidden-cm --type=merge -p '{"data":{"a":"changed"}}'
  expect_fail kubectl --as="system:serviceaccount:${NS}:readonly" -n "${NS}" \
    create configmap forbidden-create --from-literal=a=b
  expect_fail kubectl --as="system:serviceaccount:${NS}:readonly" -n "${NS}" delete pod crashloop
  # 409 AlreadyExists
  expect_fail kubectl -n "${NS}" create configmap web-config --from-literal=a=b
  # 404 NotFound
  expect_fail kubectl -n "${NS}" delete configmap does-not-exist
}

p_node_and_exec() {
  local node
  node="$(kubectl get nodes -o jsonpath='{.items[0].metadata.name}')"
  kubectl cordon "${node}"
  sleep 10
  kubectl uncordon "${node}"
  # pods/exec subresource
  kubectl -n "${NS}" exec deploy/web -- nginx -v
}

p_cleanup() {
  kubectl -n "${NS}" delete deploy bad-image --wait=true
  kubectl -n "${NS}" delete pod crashloop --wait=true
  kubectl -n "${NS}" delete deploy web --wait=true
  kubectl delete -f "${M}/20-crd.yaml" --wait=true
  kubectl delete namespace "${NS}" --wait=true --timeout=300s
}

{
  echo "# workload run started $(now_utc) cluster=${AKS}"
  printf 'phase\tstart\tend\tname\tdescription\n'
} >> "${TIMELINE_FILE}"
RUN_START="$(now_utc)"

phase setup          "namespace, service account, role, role binding" p_setup
phase deploy         "web v1: configmap + deployment(3) + service"     p_deploy
phase scale          "scale web 3 -> 5 -> 2"                           p_scale
phase config-change  "update configmap, rollout restart"               p_config_change
phase image-rollout  "set image v1 -> v2, then rollout undo"           p_image_rollout
phase patch-styles   "label, annotate, server-side apply"              p_patch_styles
phase custom-resource "CRD + Widget create/patch/delete"               p_custom_resource
phase job            "job runs to completion"                          p_job
phase secret         "secret create + replace"                         p_secret
phase large-objects  "configmaps of ~16KB/48KB/200KB/690KB, create + replace" p_large_configmaps
phase failures       "ImagePullBackOff, CrashLoopBackOff, 422, 403, 409, 404" p_failures
phase node-and-exec  "cordon/uncordon node, pods/exec"                 p_node_and_exec
if [[ "${KEEP}" == "false" ]]; then
  phase cleanup      "delete deployments, pod, CRD, namespace"         p_cleanup
fi

RUN_END="$(now_utc)"
cat > "${OUT_DIR}/workload-window.sh" <<WINDOW
# Time window of the last workload run (UTC). Sourced by collect.sh.
export WORKLOAD_FROM='${RUN_START}'
export WORKLOAD_TO='${RUN_END}'
WINDOW

log "workload finished: ${RUN_START} - ${RUN_END}"
log "phase timeline: ${TIMELINE_FILE}"
log "logs take a few minutes to reach Log Analytics. Wait ~10 minutes, then run: scripts/collect.sh check"
