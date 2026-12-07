# AKS Audit Log Files Inspection Tasks

This package adds the `Azure Kubernetes Service (AKS) Audit Log Files` inspection type.
It reads kube-apiserver audit logs exported from AKS, converts them into plain `audit.k8s.io/v1` events, and reuses the OSS Kubernetes extractors and the shared `common/k8saudit` tasks to build timelines.

## Supported input formats

`ConvertAKSAuditLogFile` accepts JSON Lines, a JSON array, or a single JSON document. Formats can be mixed in one file.

| Source | Shape | How the audit event is found |
| --- | --- | --- |
| Log Analytics `AKSAudit` / `AKSAuditAdmin` table (portal JSON export, `az monitor log-analytics query`) | Objects with PascalCase columns such as `AuditId`, `Stage`, `ObjectRef` | Columns are mapped to audit event fields. Dynamic columns serialized as JSON strings are parsed. |
| Log Analytics query REST API | `{"tables":[{"columns":[...],"rows":[...]}]}` | Rows are turned into objects keyed by column names, then handled as above. |
| `AzureDiagnostics` table | Objects with `Category` and `log_s` | `log_s` is parsed as the audit event. |
| Diagnostic setting archive (storage account or event hub) | `{"records":[{"category":...,"properties":{"log":"..."}}]}` | `properties.log` is parsed as the audit event. |
| Raw kube-apiserver audit log | `{"auditID":...,"stage":...}` | Used as it is. |

Records whose category is not `kube-audit` or `kube-audit-admin` are skipped. CSV exports are not supported.

### Assumptions about Azure formats

- Column names of `AKSAudit` / `AKSAuditAdmin` follow the [Azure Monitor table reference](https://learn.microsoft.com/azure/azure-monitor/reference/tables/aksauditadmin).
- `StageReceivedTime` is used as `stageTimestamp`. `TimeGenerated` is used when it is missing.
- `RequestObject` / `ResponseObject` (or `requestObject` / `responseObject` in raw events of every format) with the value `skipped-too-big-size-object` are dropped. The event is marked with the `audit.k8s.io/truncated` annotation only when the object the manifest is read from is missing (the response, or the request when the response is missing or a `Status`).
- Events without `kind` / `apiVersion` get `Event` / `audit.k8s.io/v1`. Events without a valid `stageTimestamp` are skipped.
- Only the `ResponseComplete` stage is used, the same as OSS Kubernetes audit log files.
- The cluster name on timelines is always `cluster`. A file must contain logs of one cluster.
- `kube-audit-admin` and `AKSAuditAdmin` exclude `get` and `list` requests, so resources only read during the period may be missing.

## Task Graph

```mermaid
graph TD
    Form[inputAuditLogFilesTask] --> Reader[auditLogFileReaderTask]
    Reader --> EventFilter[eventAuditLogFilterTask]
    Reader --> NonEventFilter["nonEventAuditLogFilterTask (K8sAuditLogProviderRef)"]
    EventFilter --> EventIngester[aksEventLogIngesterTask]
    EventFilter --> EventGrouper[aksEventLogGrouperTask]
    EventIngester --> EventMapper[aksEventLogToTimelineMapperTask]
    EventGrouper --> EventMapper
    NonEventFilter --> Common["common/k8saudit tasks"]
    Extractor["aksAuditLogExtractorTask / aksAuditLogErrorExtractorTask"] --> Common
    Common --> Tail[aksAuditLogParserTailTask]
```
