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
	"log/slog"
	"slices"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/monitor/query/azlogs"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/progress"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	azureaks "github.com/GoogleCloudPlatform/khi/pkg/task/inspection/azure/aks"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

const (
	// queryWindow is the initial time range of one Log Analytics query.
	// A query result is limited to 500,000 rows and 64 MB, so the whole range is split into windows.
	queryWindow = 10 * time.Minute
	// minQueryWindow is the smallest window used when a window is split after a partial result.
	minQueryWindow = 30 * time.Second
)

var (
	pathAuditLogStageTimestamp = structured.CompileFieldPath("stageTimestamp")
)

// logsQueryClientTask creates an azlogs client authenticated with DefaultAzureCredential
// (environment variables, workload identity, managed identity or Azure CLI login).
var logsQueryClientTask = inspectiontaskbase.DefineInspectionTask(azureaks.LogsQueryClientTaskID, func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[azureaks.LogsQueryClient] {
	return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (azureaks.LogsQueryClient, error) {
		credential, err := azidentity.NewDefaultAzureCredential(nil)
		if err != nil {
			return nil, fmt.Errorf("failed to create Azure credential: %w", err)
		}
		client, err := azlogs.NewClient(credential, nil)
		if err != nil {
			return nil, fmt.Errorf("failed to create Log Analytics query client: %w", err)
		}
		return client, nil
	}
})

var auditLogQueryTask = inspectiontaskbase.DefineInspectionTask(azureaks.AuditLogQueryTaskID, func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[[]*log.Log] {
	clientInput := coretask.Use(b, azureaks.LogsQueryClientTaskID.Ref())
	workspaceIDInput := coretask.Use(b, azureaks.InputWorkspaceIDTaskID.Ref())
	clusterNameInput := coretask.Use(b, azureaks.InputClusterNameTaskID.Ref())
	sourceTableInput := coretask.Use(b, azureaks.InputSourceTableTaskID.Ref())
	startTimeInput := coretask.Use(b, azureaks.InputStartTimeTaskID.Ref())
	endTimeInput := coretask.Use(b, azureaks.InputEndTimeTaskID.Ref())
	return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) ([]*log.Log, error) {
		if taskMode == inspectioncore.TaskModeDryRun {
			return []*log.Log{}, nil
		}
		query := azureaks.AuditLogQuery{
			Table:       sourceTableInput.Get(ctx),
			ClusterName: clusterNameInput.Get(ctx),
			StartTime:   startTimeInput.Get(ctx),
			EndTime:     endTimeInput.Get(ctx),
		}
		fetcher := &auditLogFetcher{client: clientInput.Get(ctx), workspaceID: workspaceIDInput.Get(ctx)}
		auditLogs, err := fetcher.fetchAll(ctx, query)
		if err != nil {
			return nil, err
		}
		return auditLogsToLogs(ctx, auditLogs), nil
	}
})

// auditLogFetcher runs audit log queries against one Log Analytics workspace.
type auditLogFetcher struct {
	client      azureaks.LogsQueryClient
	workspaceID string
}

// fetchAll queries the whole time range of the query window by window and returns the audit log JSONs.
func (f *auditLogFetcher) fetchAll(ctx context.Context, query azureaks.AuditLogQuery) ([][]byte, error) {
	windows := splitQueryByWindow(query, queryWindow)
	var auditLogs [][]byte
	err := progress.ForEach(ctx, windows, func(i int, window azureaks.AuditLogQuery) error {
		logsInWindow, err := f.fetchWindow(ctx, window)
		if err != nil {
			return err
		}
		auditLogs = append(auditLogs, logsInWindow...)
		return nil
	}, progress.WithUnit("windows"))
	return auditLogs, err
}

// fetchWindow queries one window. When Log Analytics returns a partial result (e.g. the result size limit is exceeded),
// the window is split in half and each half is queried again until it reaches minQueryWindow.
func (f *auditLogFetcher) fetchWindow(ctx context.Context, query azureaks.AuditLogQuery) ([][]byte, error) {
	kql := query.BuildKQL()
	timespan := newPreciseTimeInterval(query.StartTime, query.EndTime)
	response, err := f.client.QueryWorkspace(ctx, f.workspaceID, azlogs.QueryBody{Query: &kql, Timespan: &timespan}, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to query Log Analytics workspace %s: %w", f.workspaceID, err)
	}
	if response.Error == nil {
		return azureaks.ExtractAuditLogJSONs(response.QueryResults)
	}
	window := query.EndTime.Sub(query.StartTime)
	if window <= minQueryWindow {
		return nil, fmt.Errorf("log analytics returned a partial result for %s ~ %s: %w", query.StartTime.Format(time.RFC3339), query.EndTime.Format(time.RFC3339), response.Error)
	}
	slog.WarnContext(ctx, "log analytics returned a partial result, splitting the query window", "window", window.String(), "error", response.Error.Error())
	var auditLogs [][]byte
	for _, half := range splitQueryByWindow(query, window/2) {
		logsInHalf, err := f.fetchWindow(ctx, half)
		if err != nil {
			return nil, err
		}
		auditLogs = append(auditLogs, logsInHalf...)
	}
	return auditLogs, nil
}

// newPreciseTimeInterval builds a timespan keeping fractional seconds.
// azlogs.NewTimeInterval formats with RFC3339 and drops them, which would cut logs at split window boundaries
// such as 00:00:37.5 where the KQL filter uses the precise time.
func newPreciseTimeInterval(startTime, endTime time.Time) azlogs.TimeInterval {
	return azlogs.TimeInterval(startTime.UTC().Format(time.RFC3339Nano) + "/" + endTime.UTC().Format(time.RFC3339Nano))
}

// splitQueryByWindow splits the time range of the query into consecutive windows not longer than window.
func splitQueryByWindow(query azureaks.AuditLogQuery, window time.Duration) []azureaks.AuditLogQuery {
	var windows []azureaks.AuditLogQuery
	for start := query.StartTime; start.Before(query.EndTime); start = start.Add(window) {
		windowQuery := query
		windowQuery.StartTime = start
		windowQuery.EndTime = start.Add(window)
		if windowQuery.EndTime.After(query.EndTime) {
			windowQuery.EndTime = query.EndTime
		}
		windows = append(windows, windowQuery)
	}
	return windows
}

// auditLogsToLogs converts audit log JSONs into logs sorted by stageTimestamp.
func auditLogsToLogs(ctx context.Context, auditLogs [][]byte) []*log.Log {
	idGen := khictx.MustGetValue(ctx, inspectioncore.IDGenerator)
	blockStore := structured.NewDefaultLazyJSONBlockStore()
	builder := blockStore.NewBuilder(100, 256*1024)
	logs := make([]*log.Log, 0, len(auditLogs))
	for _, auditLog := range auditLogs {
		reader := structured.NewNodeReader(builder.Add(auditLog))
		timestamp, _ := reader.ReadTimestamp(pathAuditLogStageTimestamp)
		logs = append(logs, log.NewLogWithTimestamp(idGen, reader, timestamp))
	}
	builder.Flush()
	slices.SortFunc(logs, func(a, b *log.Log) int {
		return a.Timestamp.Compare(b.Timestamp)
	})
	return logs
}
