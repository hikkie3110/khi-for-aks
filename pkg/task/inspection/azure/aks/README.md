# azure/aks

Inspection type `azure-aks-log-analytics` queries kube-apiserver audit logs of an Azure Kubernetes Service (AKS) cluster
directly from an Azure Log Analytics workspace and feeds them to the shared `common/k8saudit` parsers.

## Prerequisites

- The AKS cluster has a diagnostic setting sending `kube-audit` or `kube-audit-admin` to a Log Analytics workspace.
- The machine running KHI can get an Azure token with `DefaultAzureCredential`
  (environment variables, workload identity, managed identity, or `az login`).
- The audit table uses the Analytics table plan. Basic and Auxiliary plans only support the `/search` API, which this module does not call yet.
- The identity has `Log Analytics Reader` (or any role with `Microsoft.OperationalInsights/workspaces/query/read`) on the workspace.

## Form

| Field | Description |
| --- | --- |
| Log Analytics workspace ID | Workspace GUID (not the ARM resource ID). |
| Cluster name | Matched with the tail of `_ResourceId`. |
| Audit log table | `AKSAuditAdmin` (default), `AKSAudit`, `AzureDiagnostics:kube-audit-admin`, or `AzureDiagnostics:kube-audit`. |
| End time / Duration | Query time range on `TimeGenerated`. |

## Tasks

```mermaid
graph TD
  form[workspace / cluster / table / time range forms] --> query[audit-log-query]
  client[logs-query-client] --> query
  query --> nonEvent[audit log provider: azure-aks]
  query --> event[audit-log-filter-event-audit]
  nonEvent --> k8saudit[common/k8saudit mappers]
  event --> ingester[event-log-ingester]
  event --> grouper[event-log-grouper]
  ingester --> eventMapper[event-timeline-mapper]
  grouper --> eventMapper
  k8saudit --> tail[k8saudit parser tail: azure-aks]
```

- `audit-log-query` builds KQL (`kql.go`) that projects the AKSAudit columns (resource-specific tables) or `Category` and `log_s` (`AzureDiagnostics`).
  The result is converted into `audit.k8s.io/v1` Events by `azure/aksaudit.ConvertAKSAuditLogFile`, shared with the AKS file inspection.
  Only `ResponseComplete` events of non read-only verbs are fetched.
- The time range is queried in 10 minute windows. A window that returns a partial result (for example over the
  500,000 rows / 64 MB limit) is split in half down to 30 seconds.
- Field extraction and Event mapping reuse `oss/k8s` because the converted logs have the same JSON shape as raw audit logs.

## Known limitations

- Only audit logs are supported. Container logs (`ContainerLogV2`), node logs and Kubernetes events from `KubeEvents` are not read yet.
- Only Azure public cloud endpoints are used.
- Clusters with the same name in different resource groups sending to the same workspace are merged.
