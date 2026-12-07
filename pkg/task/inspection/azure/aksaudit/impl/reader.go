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
	"io"
	"log/slog"
	"slices"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/progress"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/azure/aksaudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

var (
	pathStage          = structured.CompileFieldPath("stage")
	pathStageTimestamp = structured.CompileFieldPath("stageTimestamp")
)

// auditLogFileReaderTask converts the uploaded AKS audit log export into kube-apiserver audit logs sorted by time.
var auditLogFileReaderTask = inspectiontaskbase.DefineInspectionTask(
	aksaudit.AuditLogFileReaderTaskID,
	func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[[]*log.Log] {
		auditLogFiles := coretask.Use(b, aksaudit.InputAuditLogFilesFormTaskID.Ref())
		return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) ([]*log.Log, error) {
			if taskMode == inspectioncore.TaskModeDryRun {
				return []*log.Log{}, nil
			}
			uploadResult := auditLogFiles.Get(ctx)
			reader, err := uploadResult.GetReader()
			if err != nil {
				return nil, err
			}
			defer reader.Close()

			data, err := io.ReadAll(reader)
			if err != nil {
				return nil, err
			}
			converted, err := aksaudit.ConvertAKSAuditLogFile(data)
			if err != nil {
				return nil, err
			}
			if converted.SkippedRecords > 0 {
				slog.WarnContext(ctx, "Skipped records that are not kube-apiserver audit events", "count", converted.SkippedRecords)
			}

			idGen := khictx.MustGetValue(ctx, inspectioncore.IDGenerator)
			blockStore := structured.NewDefaultLazyJSONBlockStore()
			builder := blockStore.NewBuilder(100, 256*1024)
			var logs []*log.Log
			invalidTimestamps := 0
			err = progress.ForEach(ctx, converted.Events, func(i int, event []byte) error {
				node := builder.Add(event)
				nodeReader := structured.NewNodeReader(node)
				// Only the ResponseComplete stage is used, the same as OSS Kubernetes audit log files.
				if nodeReader.ReadStringOrDefault(pathStage, "") != "ResponseComplete" {
					return nil
				}
				ts, err := nodeReader.ReadTimestamp(pathStageTimestamp)
				if err != nil {
					// An event without a valid time would move the start of the inspection range to year 1.
					invalidTimestamps++
					return nil
				}
				logs = append(logs, log.NewLogWithTimestamp(idGen, nodeReader, ts))
				return nil
			}, progress.WithUnit("events"))
			if err != nil {
				return nil, err
			}
			builder.Flush()
			if invalidTimestamps > 0 {
				slog.WarnContext(ctx, "Skipped audit events without a valid stageTimestamp", "count", invalidTimestamps)
			}

			slices.SortFunc(logs, func(a, b *log.Log) int {
				return a.Timestamp.Compare(b.Timestamp)
			})
			metadataSet := khictx.MustGetValue(ctx, inspectionmetadata.MapContextKey)
			header := typedmap.GetOrDefault(metadataSet, inspectionmetadata.HeaderMetadataKey, &inspectionmetadata.HeaderMetadata{})
			if len(logs) > 0 {
				header.StartTimeUnixSeconds = logs[0].Timestamp.Unix()
				header.EndTimeUnixSeconds = logs[len(logs)-1].Timestamp.Unix()
			}
			return logs, nil
		}
	},
)
