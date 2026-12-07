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

package aksaudit_impl

import (
	"context"

	"github.com/GoogleCloudPlatform/khi/pkg/common/patternfinder"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/azure/aksaudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	ossk8s "github.com/GoogleCloudPlatform/khi/pkg/task/inspection/oss/k8s"
)

var _ inspectiontaskbase.TimelineMapper[struct{}] = (*aksEventTimelineMapper)(nil)

var aksEventLogIngesterTask = inspectiontaskbase.DefineLogIngesterTask(
	aksaudit.AKSEventLogIngesterTaskID,
	aksaudit.EventAuditLogFilterTaskID.Ref(),
	func(b *coretask.Binder) inspectiontaskbase.LogIngesterFunc {
		finder := coretask.Use(b, k8saudit.ResourceUIDPatternFinderTaskID.Ref())
		return func(ctx context.Context, l *log.Log) (*khifilev6.LogChangeSet, error) {
			return ossk8s.ProcessOSSK8sEventLog(l, finder.Get(ctx))
		}
	},
)

var aksEventLogGrouperTask = inspectiontaskbase.DefineLogGrouperTask(
	aksaudit.AKSEventLogGrouperTaskID,
	aksaudit.EventAuditLogFilterTaskID.Ref(),
	func(b *coretask.Binder) inspectiontaskbase.LogGrouperFunc {
		return func(ctx context.Context, l *log.Log) string {
			event, err := ossk8s.ExtractOSSK8sEvent(l.NodeReader)
			if err != nil {
				return "unknown"
			}
			return event.ResourceIdentity().String()
		}
	},
)

var aksEventLogToTimelineMapperTask = inspectiontaskbase.DefineLogToTimelineMapperTask(
	aksaudit.AKSEventLogToTimelineMapperTaskID,
	inspectiontaskbase.TimelineMapperInputs{
		LogIngester: aksaudit.AKSEventLogIngesterTaskID.Ref(),
		GroupedLogs: aksaudit.AKSEventLogGrouperTaskID.Ref(),
	},
	func(b *coretask.Binder) inspectiontaskbase.TimelineMapper[struct{}] {
		return &aksEventTimelineMapper{finder: coretask.Use(b, k8saudit.ResourceUIDPatternFinderTaskID.Ref())}
	},
	inspectioncore.FeatureTaskLabel(
		"AKS Kubernetes Event Logs",
		"Gather Kubernetes events recorded in AKS audit logs to visualize resource lifecycle and operational events.",
		2000,
		true,
	),
)

type aksEventTimelineMapper struct {
	inspectiontaskbase.StatelessMapperBase
	finder coretask.Input[patternfinder.PatternFinder[*k8saudit.ResourceIdentity]]
}

// ProcessLogByGroup implements inspectiontaskbase.TimelineMapper.
func (m *aksEventTimelineMapper) ProcessLogByGroup(ctx context.Context, l *log.Log, _ struct{}) (*khifilev6.TimelineChangeSet, struct{}, error) {
	cs, err := ossk8s.MapOSSK8sEventLog(ctx, l, m.finder.Get(ctx))
	return cs, struct{}{}, err
}
