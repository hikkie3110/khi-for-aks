// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package azureaks

import (
	"time"

	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
)

// AKSTaskPrefix is the prefix of task IDs defined for the AKS inspection.
const AKSTaskPrefix = "khi.google.com/azure/aks/"

// InputWorkspaceIDTaskID is the form task ID for the Log Analytics workspace ID (GUID).
var InputWorkspaceIDTaskID = taskid.NewDefaultImplementationID[string](AKSTaskPrefix + "form/workspace-id")

// InputClusterNameTaskID is the form task ID for the AKS cluster name.
var InputClusterNameTaskID = taskid.NewDefaultImplementationID[string](AKSTaskPrefix + "form/cluster-name")

// InputSourceTableTaskID is the form task ID for the Log Analytics table that stores the audit logs.
var InputSourceTableTaskID = taskid.NewDefaultImplementationID[SourceTable](AKSTaskPrefix + "form/source-table")

// InputEndTimeTaskID is the form task ID for the end of the query time range.
var InputEndTimeTaskID = taskid.NewDefaultImplementationID[time.Time](AKSTaskPrefix + "form/end-time")

// InputDurationTaskID is the form task ID for the length of the query time range.
var InputDurationTaskID = taskid.NewDefaultImplementationID[time.Duration](AKSTaskPrefix + "form/duration")

// InputStartTimeTaskID is the task ID computing the start of the query time range from end time and duration.
var InputStartTimeTaskID = taskid.NewDefaultImplementationID[time.Time](AKSTaskPrefix + "input/start-time")

// LogsQueryClientTaskID is the task ID providing the Log Analytics query client.
var LogsQueryClientTaskID = taskid.NewDefaultImplementationID[LogsQueryClient](AKSTaskPrefix + "logs-query-client")

// AuditLogQueryTaskID is the task ID querying kube-apiserver audit logs from Log Analytics.
var AuditLogQueryTaskID = taskid.NewDefaultImplementationID[[]*log.Log](AKSTaskPrefix + "audit-log-query")

// NonEventAuditLogFilterTaskID is the AKS implementation of the k8saudit log provider.
var NonEventAuditLogFilterTaskID = taskid.NewImplementationID(k8saudit.K8sAuditLogProviderRef, "azure-aks")

// EventAuditLogFilterTaskID is the task ID filtering audit logs that record Kubernetes Event writes.
var EventAuditLogFilterTaskID = taskid.NewDefaultImplementationID[[]*log.Log](AKSTaskPrefix + "audit-log-filter-event-audit")

// AKSEventLogIngesterTaskID is the task ID ingesting Kubernetes Event logs.
var AKSEventLogIngesterTaskID = taskid.NewDefaultImplementationID[struct{}](AKSTaskPrefix + "event-log-ingester")

// AKSEventLogGrouperTaskID is the task ID grouping Kubernetes Event logs by involved object.
var AKSEventLogGrouperTaskID = taskid.NewDefaultImplementationID[inspectiontaskbase.LogGroupMap](AKSTaskPrefix + "event-log-grouper")

// AKSEventLogToTimelineMapperTaskID is the task ID mapping Kubernetes Event logs to timelines.
var AKSEventLogToTimelineMapperTaskID = taskid.NewDefaultImplementationID[struct{}](AKSTaskPrefix + "event-timeline-mapper")

// AKSAuditLogExtractorTaskID is the AKS implementation of the k8saudit field set extractor.
var AKSAuditLogExtractorTaskID = taskid.NewImplementationID(k8saudit.K8sAuditLogExtractorRef, "azure-aks")

// AKSAuditLogErrorExtractorTaskID is the AKS implementation of the k8saudit error extractor.
var AKSAuditLogErrorExtractorTaskID = taskid.NewImplementationID(k8saudit.K8sAuditLogErrorExtractorRef, "azure-aks")

// AKSAuditLogParserTailTaskID is the AKS implementation of the k8saudit parser tail task.
var AKSAuditLogParserTailTaskID = taskid.NewImplementationID(k8saudit.K8sAuditLogParserTailRef, "azure-aks")
