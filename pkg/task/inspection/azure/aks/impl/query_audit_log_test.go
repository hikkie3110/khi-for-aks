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
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/monitor/query/azlogs"
	"github.com/google/go-cmp/cmp"

	inspectiontest "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/test"
	tasktest "github.com/GoogleCloudPlatform/khi/pkg/core/task/test"
	azureaks "github.com/GoogleCloudPlatform/khi/pkg/task/inspection/azure/aks"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// fakeLogsQueryClient returns one audit log per query whose stageTimestamp is the start of the queried window,
// and a partial error for windows longer than partialErrorAbove.
type fakeLogsQueryClient struct {
	partialErrorAbove time.Duration
	queriedWindows    []string
}

func (c *fakeLogsQueryClient) QueryWorkspace(ctx context.Context, workspaceID string, body azlogs.QueryBody, options *azlogs.QueryWorkspaceOptions) (azlogs.QueryWorkspaceResponse, error) {
	startTime, endTime, err := body.Timespan.Values()
	if err != nil {
		return azlogs.QueryWorkspaceResponse{}, err
	}
	c.queriedWindows = append(c.queriedWindows, fmt.Sprintf("%s-%s", startTime.Format("15:04"), endTime.Format("15:04")))
	if endTime.Sub(startTime) > c.partialErrorAbove {
		return azlogs.QueryWorkspaceResponse{QueryResults: azlogs.QueryResults{Error: &azlogs.ErrorInfo{Code: "PartialError"}}}, nil
	}
	auditIDColumn, stageColumn, verbColumn, timeColumn, requestColumn := "AuditId", "Stage", "Verb", "StageReceivedTime", "RequestObject"
	return azlogs.QueryWorkspaceResponse{QueryResults: azlogs.QueryResults{Tables: []azlogs.Table{{
		Columns: []azlogs.Column{{Name: &auditIDColumn}, {Name: &stageColumn}, {Name: &verbColumn}, {Name: &timeColumn}, {Name: &requestColumn}},
		Rows:    []azlogs.Row{{"audit-" + startTime.Format("1504"), "ResponseComplete", "create", startTime.Format(time.RFC3339Nano), nil}},
	}}}}, nil
}

// TestAuditLogQueryTask verifies windows are queried, split on partial results, and returned as sorted logs.
func TestAuditLogQueryTask(t *testing.T) {
	startTime := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	testCases := []struct {
		name              string
		taskMode          inspectioncore.InspectionTaskModeType
		partialErrorAbove time.Duration
		wantWindows       []string
		wantTimestamps    []time.Time
	}{
		// Dry run does not call Log Analytics.
		{
			name:              "dry run",
			taskMode:          inspectioncore.TaskModeDryRun,
			partialErrorAbove: time.Hour,
		},
		// A 15 minute range is split into 10 minute and 5 minute windows.
		{
			name:              "splits by window",
			taskMode:          inspectioncore.TaskModeRun,
			partialErrorAbove: time.Hour,
			wantWindows:       []string{"00:00-00:10", "00:10-00:15"},
			wantTimestamps:    []time.Time{startTime, startTime.Add(10 * time.Minute)},
		},
		// A window returning a partial result is split in half and queried again.
		{
			name:              "splits on partial result",
			taskMode:          inspectioncore.TaskModeRun,
			partialErrorAbove: 5 * time.Minute,
			wantWindows:       []string{"00:00-00:10", "00:00-00:05", "00:05-00:10", "00:10-00:15"},
			wantTimestamps:    []time.Time{startTime, startTime.Add(5 * time.Minute), startTime.Add(10 * time.Minute)},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeLogsQueryClient{partialErrorAbove: tc.partialErrorAbove}

			gotLogs, _, err := inspectiontest.Run(t, inspectiontest.WithDefaultTestInspectionTaskContext(t.Context()), auditLogQueryTask, tc.taskMode, nil,
				tasktest.Given(azureaks.LogsQueryClientTaskID.Ref(), azureaks.LogsQueryClient(client)),
				tasktest.Given(azureaks.InputWorkspaceIDTaskID.Ref(), "00000000-0000-0000-0000-000000000000"),
				tasktest.Given(azureaks.InputClusterNameTaskID.Ref(), "aks1"),
				tasktest.Given(azureaks.InputSourceTableTaskID.Ref(), azureaks.SourceTableAKSAuditAdmin),
				tasktest.Given(azureaks.InputStartTimeTaskID.Ref(), startTime),
				tasktest.Given(azureaks.InputEndTimeTaskID.Ref(), startTime.Add(15*time.Minute)),
			)

			if err != nil {
				t.Fatalf("auditLogQueryTask returned unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.wantWindows, client.queriedWindows); diff != "" {
				t.Errorf("queried windows mismatch (-want +got):\n%s", diff)
			}
			var gotTimestamps []time.Time
			for _, l := range gotLogs {
				gotTimestamps = append(gotTimestamps, l.Timestamp)
			}
			if diff := cmp.Diff(tc.wantTimestamps, gotTimestamps); diff != "" {
				t.Errorf("log timestamps mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestAuditLogQueryTaskPartialErrorAtMinimumWindow verifies a partial result at the smallest window fails the task.
func TestAuditLogQueryTaskPartialErrorAtMinimumWindow(t *testing.T) {
	startTime := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	client := &fakeLogsQueryClient{partialErrorAbove: 0}

	_, _, err := inspectiontest.Run(t, inspectiontest.WithDefaultTestInspectionTaskContext(t.Context()), auditLogQueryTask, inspectioncore.TaskModeRun, nil,
		tasktest.Given(azureaks.LogsQueryClientTaskID.Ref(), azureaks.LogsQueryClient(client)),
		tasktest.Given(azureaks.InputWorkspaceIDTaskID.Ref(), "00000000-0000-0000-0000-000000000000"),
		tasktest.Given(azureaks.InputClusterNameTaskID.Ref(), "aks1"),
		tasktest.Given(azureaks.InputSourceTableTaskID.Ref(), azureaks.SourceTableAKSAuditAdmin),
		tasktest.Given(azureaks.InputStartTimeTaskID.Ref(), startTime),
		tasktest.Given(azureaks.InputEndTimeTaskID.Ref(), startTime.Add(time.Minute)),
	)

	if err == nil {
		t.Errorf("auditLogQueryTask error = nil, want an error")
	}
}

// TestNewPreciseTimeInterval verifies fractional seconds are kept in the timespan.
func TestNewPreciseTimeInterval(t *testing.T) {
	startTime := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	endTime := startTime.Add(37500 * time.Millisecond)

	got := newPreciseTimeInterval(startTime, endTime)

	want := azlogs.TimeInterval("2026-12-01T00:00:00Z/2026-12-01T00:00:37.5Z")
	if got != want {
		t.Errorf("newPreciseTimeInterval() = %s, want %s", got, want)
	}
	gotStart, gotEnd, err := got.Values()
	if err != nil {
		t.Fatalf("TimeInterval.Values() returned unexpected error: %v", err)
	}
	if !gotStart.Equal(startTime) || !gotEnd.Equal(endTime) {
		t.Errorf("TimeInterval.Values() = %v, %v, want %v, %v", gotStart, gotEnd, startTime, endTime)
	}
}
