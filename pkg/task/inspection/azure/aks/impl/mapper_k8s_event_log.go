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
	"fmt"

	"github.com/GoogleCloudPlatform/khi/pkg/common/patternfinder"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	azureaks "github.com/GoogleCloudPlatform/khi/pkg/task/inspection/azure/aks"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	ossk8s "github.com/GoogleCloudPlatform/khi/pkg/task/inspection/oss/k8s"
)

var _ inspectiontaskbase.TimelineMapper[struct{}] = (*aksEventTimelineMapper)(nil)

var aksEventLogIngesterTask = inspectiontaskbase.DefineLogIngesterTask(
	azureaks.AKSEventLogIngesterTaskID,
	azureaks.EventAuditLogFilterTaskID.Ref(),
	func(b *coretask.Binder) inspectiontaskbase.LogIngesterFunc {
		finder := coretask.Use(b, k8saudit.ResourceUIDPatternFinderTaskID.Ref())
		return func(ctx context.Context, l *log.Log) (*khifilev6.LogChangeSet, error) {
			return processAKSEventLog(l, finder.Get(ctx))
		}
	},
)

var aksEventLogGrouperTask = inspectiontaskbase.DefineLogGrouperTask(
	azureaks.AKSEventLogGrouperTaskID,
	azureaks.EventAuditLogFilterTaskID.Ref(),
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
	azureaks.AKSEventLogToTimelineMapperTaskID,
	inspectiontaskbase.TimelineMapperInputs{
		LogIngester: azureaks.AKSEventLogIngesterTaskID.Ref(),
		GroupedLogs: azureaks.AKSEventLogGrouperTaskID.Ref(),
	},
	func(b *coretask.Binder) inspectiontaskbase.TimelineMapper[struct{}] {
		return &aksEventTimelineMapper{finder: coretask.Use(b, k8saudit.ResourceUIDPatternFinderTaskID.Ref())}
	},
	inspectioncore.FeatureTaskLabel(
		"Kubernetes Event Logs",
		"Gather Kubernetes event logs recorded in the AKS audit logs to visualize resource lifecycle and operational events.",
		2000,
		true,
	),
)

// aksEventTimelineMapper maps Kubernetes Event logs recorded in audit logs to the involved resource timelines.
type aksEventTimelineMapper struct {
	inspectiontaskbase.StatelessMapperBase
	finder coretask.Input[patternfinder.PatternFinder[*k8saudit.ResourceIdentity]]
}

// ProcessLogByGroup implements inspectiontaskbase.TimelineMapper.
func (m *aksEventTimelineMapper) ProcessLogByGroup(ctx context.Context, l *log.Log, _ struct{}) (*khifilev6.TimelineChangeSet, struct{}, error) {
	cs, err := mapAKSEventLog(ctx, l, m.finder.Get(ctx))
	return cs, struct{}{}, err
}

func mapAKSEventLog(ctx context.Context, l *log.Log, finder patternfinder.PatternFinder[*k8saudit.ResourceIdentity]) (*khifilev6.TimelineChangeSet, error) {
	event, err := ossk8s.ExtractOSSK8sEvent(l.NodeReader)
	if err != nil {
		return nil, fmt.Errorf("failed to get k8s event fieldset: %w", err)
	}
	cs := khifilev6.NewTimelineChangeSet(l)
	cs.AddEvent(k8saudit.MustResourceTimeline(ctx, "cluster", event.ResourceIdentity()))
	if event.Message != "" && finder != nil {
		matches := patternfinder.FindAllWithStarterRunes(event.Message, finder, true, k8saudit.EventMessageUIDStarterRunes...)
		for _, match := range matches {
			cs.AddEvent(k8saudit.MustResourceTimeline(ctx, "cluster", match.Value))
		}
	}
	return cs, nil
}

func processAKSEventLog(l *log.Log, finder patternfinder.PatternFinder[*k8saudit.ResourceIdentity]) (*khifilev6.LogChangeSet, error) {
	cs, err := khifilev6.NewLogChangeSet(l)
	if err != nil {
		return nil, err
	}
	cs.SetLogType(k8saudit.LogTypeEvent)
	cs.SetTimestamp(l.Timestamp)
	event, err := ossk8s.ExtractOSSK8sEvent(l.NodeReader)
	if err != nil {
		return nil, fmt.Errorf("failed to get k8s event fieldset: %w", err)
	}
	cs.SetSummary(k8saudit.FormatEventSummary(event.Reason, event.Message, finder))
	cs.SetSeverity(inspectioncore.SeverityUnknown)
	return cs, nil
}
