<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./docs/images/logo-dark.svg">
    <img alt="Kubernetes History Inspector" src="./docs/images/logo-light.svg" width="50%">
  </picture>
</p>
<table align="center">
  <tr>
    <td align="center">
      Language: English | <a href="./README.ja.md">日本語</a>
    </td>
  </tr>
  <tr>
    <td align="center">
      <a href="https://opensource.org/licenses/Apache-2.0"><img src="https://img.shields.io/badge/License-Apache_2.0-blue.svg" alt="License"></a>
    </td>
  </tr>
</table>

<hr/>

# Kubernetes History Inspector for AKS

This repository is a fork of [Kubernetes History Inspector (KHI)](https://github.com/GoogleCloudPlatform/khi) adapted for **Azure Kubernetes Service (AKS)**.
It reads AKS kube-apiserver audit logs (`kube-audit` / `kube-audit-admin`), either directly from Azure Log Analytics or from exported files, and visualizes resource changes in your cluster as timelines and topology diagrams.
No agent needs to be installed in the cluster.

> [!WARNING]
> **This has not been verified on a real AKS cluster yet.** Azure column names and query behavior are implemented from the Azure Monitor documentation and are covered by unit tests only.
> A real-cluster verification kit is in [test/aks-e2e](/test/aks-e2e/README.md). If something does not work, please [open an issue](https://github.com/hikkie3110/khi-for-aks/issues).

<table width="100%">
  <thead>
    <tr>
      <th width="50%" align="center">Timeline view</th>
      <th width="50%" align="center">Topology view</th>
    </tr>
  </thead>
  <tbody>
    <tr>
      <td valign="top" align="center">
        <img alt="Timeline view" src="./docs/images/timeline.png" width="100%">
        <p align="left">Timeline view visualizes resource status change timings with timeline charts and manifest diffs from Kubernetes audit logs.</p>
      </td>
      <td valign="top" align="center">
        <img alt="Topology view" src="./docs/images/topology-view.png" width="100%">
        <p align="left">Topology view visualizes relationships among Kubernetes resources, solely from kube-apiserver audit logs.</p>
      </td>
    </tr>
  </tbody>
</table>

## Inspection types for AKS

| Inspection type (name in the UI) | Log source | Azure credentials | Best for |
| --- | --- | --- | --- |
| **Azure Kubernetes Service (Log Analytics)** | Queries a Log Analytics workspace directly | Required | Everyday investigation: just pick a time range and a cluster name |
| **Azure Kubernetes Service (AKS) Audit Log Files** | Upload exported audit log files (JSON / JSONL) | Not required (only for whoever exports them) | The KHI machine cannot reach Azure, logs were handed to you, or logs are archived in a storage account |
| OSS Kubernetes Log Files | Upload kube-apiserver audit logs reshaped to JSONL | Not required | Fallback when neither of the above fits ([guide, Japanese](/docs/ja/setup-guide/aks-audit-logs.md)) |

Only **kube-apiserver audit logs** are supported for now. Container logs (`ContainerLogV2`), node logs and Kubernetes events in the `KubeEvents` table are not read yet.

## Prerequisites

### Azure

- **Azure CLI** (`az`) installed and signed in with `az login`
- The AKS cluster's **diagnostic settings** send `kube-audit-admin` (or `kube-audit`) to a Log Analytics workspace (see "1. Diagnostic settings" below)
- The audit log table uses the **Analytics plan** (the default). Tables on the Basic or Auxiliary plan cannot be read.
- These Azure RBAC roles:

| Task | Role | Scope |
| --- | --- | --- |
| Create the diagnostic setting (once) | `Monitoring Contributor` (or any role with `Microsoft.Insights/diagnosticSettings/write`) | AKS cluster |
| Read Log Analytics from KHI / export logs | `Log Analytics Reader` (or any role with `Microsoft.OperationalInsights/workspaces/query/read`) | Log Analytics workspace |

### Machine running KHI

- Latest Google Chrome (KHI is only tested on Chrome)
- There is no prebuilt container image for this fork, so you build it from source. You need `git`, `make`, Go 1.27.3 or later and Node.js 26 ([`.node-version`](/.node-version)).
- `docker` if you want to run it in a container

## 1. Send audit logs to Log Analytics with a diagnostic setting

```bash
RG=<resource group of the AKS cluster>     # not the MC_ node resource group
AKS=<AKS cluster name>
WS_RG=<resource group of the workspace>
WS=<Log Analytics workspace name>

AKS_ID=$(az aks show -g "$RG" -n "$AKS" --query id -o tsv)
WS_ID=$(az monitor log-analytics workspace show -g "$WS_RG" -n "$WS" --query id -o tsv)

az monitor diagnostic-settings create \
  --name khi-audit \
  --resource "$AKS_ID" \
  --workspace "$WS_ID" \
  --export-to-resource-specific true \
  --logs '[{"category":"kube-audit-admin","enabled":true}]'
```

- With `--export-to-resource-specific true` logs go to the `AKSAuditAdmin` table (recommended); without it they go to `AzureDiagnostics`. KHI reads both.
- `kube-audit-admin` excludes `get` / `list`, so it is cheaper and is enough for KHI timelines.
- Only logs produced **after** the setting is enabled are sent, and they can take a few minutes to arrive.
- In the portal: AKS cluster → Monitoring → Diagnostic settings → Add diagnostic setting → check `Kubernetes Audit Admin Logs` → Send to Log Analytics workspace → Destination table "Resource specific" → Save.

The **workspace ID (GUID)** that KHI asks for is not the resource ID. Get it with:

```bash
az monitor log-analytics workspace show -g "$WS_RG" -n "$WS" --query customerId -o tsv
```

## 2. Build and start KHI

### Run locally (recommended)

KHI authenticates with the Azure SDK's `DefaultAzureCredential`, so it can read Log Analytics on any machine where you ran `az login`.

```bash
git clone https://github.com/hikkie3110/khi-for-aks.git
cd khi-for-aks
(cd web && npm install)   # installs frontend packages
make build                # generates code and builds the frontend and backend into ./khi

az login
./khi
```

Open `http://localhost:8080` in your browser.

### Run in a container

<details>

The container does not include the Azure CLI, so `az login` credentials cannot be used. Pass service principal environment variables instead (`EnvironmentCredential` in `DefaultAzureCredential`). They are not needed if you only use file upload.

```bash
(cd web && npm install)
make build                          # the image includes the generated code and the built frontend
docker build -t khi-for-aks .

docker run --rm -p 127.0.0.1:8080:8080 \
  -e AZURE_TENANT_ID -e AZURE_CLIENT_ID -e AZURE_CLIENT_SECRET \
  khi-for-aks
```

Grant the service principal `Log Analytics Reader` on the workspace. When running on an Azure VM or similar, a managed identity also works.

</details>

## 3. Usage

Every type follows the same flow: New Inspection → choose the inspection type → fill in the form → Run → Open the timeline when it finishes. See the [User Guide](/docs/en/guide/00-introduction.md) for the UI.

### Azure Kubernetes Service (Log Analytics)

Queries the Log Analytics workspace directly.

| Field | What to enter |
| --- | --- |
| Log Analytics workspace ID | The workspace ID (GUID), shown as "Workspace ID" on the workspace overview page |
| Cluster name | The AKS cluster name, matched against the end of `_ResourceId` |
| Audit log table | `AKSAuditAdmin` (default), `AKSAudit`, `AzureDiagnostics:kube-audit-admin` or `AzureDiagnostics:kube-audit`, matching your diagnostic setting |
| End time / Duration | The time range to inspect |

- Only `ResponseComplete` events for verbs other than `get` / `list` / `watch` are fetched.
- The range is queried in 10-minute chunks; chunks that hit the Log Analytics limits (about 500,000 rows / 64 MB) are split further and fetched again.
- If clusters with the same name in other resource groups send logs to the same workspace, their logs are mixed in.
- Only the Azure public cloud endpoint is used (Azure Government / China are not supported).

### Azure Kubernetes Service (AKS) Audit Log Files

Upload exported audit logs to "AKS Audit Log File". The following formats are read as-is (JSON arrays or JSON Lines):

- Query results of the `AKSAudit` / `AKSAuditAdmin` tables (portal JSON export, `az monitor log-analytics query` output, Log Analytics query REST API responses)
- `AzureDiagnostics` rows (the `log_s` column is parsed as an audit event)
- Diagnostic setting archives sent to a storage account / Event Hub (`{"records":[...]}`)
- Raw kube-apiserver audit logs

Example: export a time range from `AKSAuditAdmin`

```bash
WS_GUID=$(az monitor log-analytics workspace show -g "$WS_RG" -n "$WS" --query customerId -o tsv)

az monitor log-analytics query \
  --workspace "$WS_GUID" \
  --analytics-query "AKSAuditAdmin
    | where TimeGenerated between (datetime(2026-12-07T00:00:00Z) .. datetime(2026-12-07T06:00:00Z))
    | where _ResourceId endswith '/managedclusters/$AKS'
    | where Verb !in ('get', 'list', 'watch')" \
  -o json > aks_audit.json
```

- The cluster name on the timeline is always `cluster`. Put logs of only one cluster in a file.
- A single query returns at most about 500,000 rows / 64 MB, and the output is cut off beyond that. For busy clusters, split the time range into several files.
- CSV exports are not supported.
- Audit logs contain request and response bodies. Handle the files with care.

### OSS Kubernetes Log Files (fallback)

If neither of the above can read your logs, reshape them into kube-apiserver-style JSONL and load them with "OSS Kubernetes Log Files", inherited from upstream KHI. See [Visualizing AKS audit logs with KHI (Japanese)](/docs/ja/setup-guide/aks-audit-logs.md).

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| Authentication error with the Log Analytics type | You ran `az login` and `az account show` shows the right tenant. In a container, the `AZURE_*` variables are passed |
| Permission error (403) | The identity has `Log Analytics Reader` on the workspace |
| Table not found | "Audit log table" matches the diagnostic setting's destination mode (resource specific → `AKSAuditAdmin`, Azure diagnostics → `AzureDiagnostics:...`) |
| Run succeeds but the timeline is empty | The diagnostic setting was enabled during the range, the cluster name is right, and `AKSAuditAdmin \| take 10` returns rows in the portal's Logs page |
| No Pod or node logs | Only audit logs are supported for now |

## About upstream KHI and Google Cloud features

This fork is based on [GoogleCloudPlatform/khi](https://github.com/GoogleCloudPlatform/khi). The upstream Google Cloud features (GKE, Cloud Composer, Cloud Logging and so on) are still in the code, but this fork neither tests nor documents them. For Google Cloud, use the upstream repository and its official image `gcr.io/kubernetes-history-inspector/release`.

Other documentation (inherited from upstream):

- [User Guide](/docs/en/guide/00-introduction.md)
- [Job Mode Guide](/docs/en/setup-guide/job-mode.md) (create `.khi` files without starting the web server)
- [Development Guide](/docs/en/development-contribution/development-guide.md)

## Disclaimer

This fork is not an official product of Microsoft or Google. Please report bugs and feature requests in [this repository's issues](https://github.com/hikkie3110/khi-for-aks/issues).

> [!IMPORTANT]
> Do not expose the KHI port on the internet.
> KHI itself does not provide any authentication or authorization and is intended to be accessed only by its local user.
