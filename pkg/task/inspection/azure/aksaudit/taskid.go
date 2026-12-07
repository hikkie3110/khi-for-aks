// Copyright 2025 Google LLC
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

package aksaudit

import (
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/server/upload"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
)

// AKSTaskPrefix is the prefix of the task IDs defined for AKS audit log files.
const AKSTaskPrefix = "khi.google.com/azure/aks-audit/"

// InputAuditLogFilesFormTaskID is the task ID of the form that receives AKS audit log export files.
var InputAuditLogFilesFormTaskID = taskid.NewDefaultImplementationID[upload.UploadResult](AKSTaskPrefix + "form/aks-audit-log-files")

// AuditLogFileReaderTaskID is the task ID of the task converting uploaded AKS audit log exports into kube-apiserver audit logs.
var AuditLogFileReaderTaskID = taskid.NewDefaultImplementationID[[]*log.Log](AKSTaskPrefix + "audit-log-reader")

// NonEventAuditLogFilterTaskID is the AKS implementation of the Kubernetes audit log provider.
var NonEventAuditLogFilterTaskID = taskid.NewImplementationID(k8saudit.K8sAuditLogProviderRef, "aks")

// EventAuditLogFilterTaskID is the task ID of the task selecting audit logs that create Kubernetes events.
var EventAuditLogFilterTaskID = taskid.NewDefaultImplementationID[[]*log.Log](AKSTaskPrefix + "audit-log-filter-event-audit")

// AKSEventLogIngesterTaskID is the task ID of the ingester for Kubernetes events found in AKS audit logs.
var AKSEventLogIngesterTaskID = taskid.NewDefaultImplementationID[struct{}](AKSTaskPrefix + "event-log-ingester")

// AKSEventLogGrouperTaskID is the task ID of the grouper for Kubernetes events found in AKS audit logs.
var AKSEventLogGrouperTaskID = taskid.NewDefaultImplementationID[inspectiontaskbase.LogGroupMap](AKSTaskPrefix + "event-log-grouper")

// AKSEventLogToTimelineMapperTaskID is the task ID of the timeline mapper for Kubernetes events found in AKS audit logs.
var AKSEventLogToTimelineMapperTaskID = taskid.NewDefaultImplementationID[struct{}](AKSTaskPrefix + "event-timeline-mapper")

// AKSAuditLogExtractorTaskID is the AKS implementation of the Kubernetes audit log extractor.
var AKSAuditLogExtractorTaskID = taskid.NewImplementationID(k8saudit.K8sAuditLogExtractorRef, "aks")

// AKSAuditLogErrorExtractorTaskID is the AKS implementation of the Kubernetes audit log error extractor.
var AKSAuditLogErrorExtractorTaskID = taskid.NewImplementationID(k8saudit.K8sAuditLogErrorExtractorRef, "aks")

// AKSAuditLogParserTailTaskID is the AKS implementation of the tail task of Kubernetes audit log parsing.
var AKSAuditLogParserTailTaskID = taskid.NewImplementationID(k8saudit.K8sAuditLogParserTailRef, "aks")
