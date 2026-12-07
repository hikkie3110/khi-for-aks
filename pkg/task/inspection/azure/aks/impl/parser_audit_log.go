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

package azureaks_impl

import (
	"context"

	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	azureaks "github.com/GoogleCloudPlatform/khi/pkg/task/inspection/azure/aks"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	ossk8s "github.com/GoogleCloudPlatform/khi/pkg/task/inspection/oss/k8s"
)

// AKS audit logs in Log Analytics are reshaped into raw audit.k8s.io/v1 Event JSON by the query,
// so the extractors of the OSS Kubernetes inspection are reused as is.

var aksAuditLogExtractorTask = coretask.DefineConstant(
	azureaks.AKSAuditLogExtractorTaskID,
	ossk8s.ExtractOSSK8sAuditLog,
)

var aksAuditLogErrorExtractorTask = coretask.DefineConstant(
	azureaks.AKSAuditLogErrorExtractorTaskID,
	ossk8s.ExtractOSSK8sAuditLogError,
)

var nonEventAuditLogFilterTask = inspectiontaskbase.DefineLogFilterTask(
	azureaks.NonEventAuditLogFilterTaskID,
	azureaks.AuditLogQueryTaskID.Ref(),
	func(b *coretask.Binder) inspectiontaskbase.LogFilterFunc {
		return func(ctx context.Context, l *log.Log) bool {
			isNonEvent, _ := ossk8s.ExtractOSSK8sIsNonEventAuditLog(l.NodeReader)
			return isNonEvent
		}
	},
)

var eventAuditLogFilterTask = inspectiontaskbase.DefineLogFilterTask(
	azureaks.EventAuditLogFilterTaskID,
	azureaks.AuditLogQueryTaskID.Ref(),
	func(b *coretask.Binder) inspectiontaskbase.LogFilterFunc {
		return func(ctx context.Context, l *log.Log) bool {
			isEvent, _ := ossk8s.ExtractOSSK8sIsEventAuditLog(l.NodeReader)
			return isEvent
		}
	},
)

var aksAuditLogParserTailTask = coretask.DefineTailTask(
	azureaks.AKSAuditLogParserTailTaskID,
	[]coretask.Dependency{
		k8saudit.NonSuccessLogLogToTimelineMapperTaskID.Ref(),
		k8saudit.NamespaceRequestLogToTimelineMapperTaskID.Ref(),
		k8saudit.ResourceRevisionLogToTimelineMapperTaskID.Ref(),
		k8saudit.ConditionLogToTimelineMapperTaskID.Ref(),
		k8saudit.ResourceOwnerReferenceTimelineMapperTaskID.Ref(),
		k8saudit.PodPhaseLogToTimelineMapperTaskID.Ref(),
		k8saudit.EndpointResourceLogToTimelineMapperTaskID.Ref(),
		k8saudit.ContainerLogToTimelineMapperTaskID.Ref(),
	},
	inspectioncore.FeatureTaskLabel("Kubernetes Audit Logs", `Gather kube-apiserver audit logs of the AKS cluster from Log Analytics to visualize resource modifications and API call histories on associated timelines.`, 1001, true),
)
