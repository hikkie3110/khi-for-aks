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
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/common"
	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/formtask"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	azureaks "github.com/GoogleCloudPlatform/khi/pkg/task/inspection/azure/aks"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

var inputEndTimeTask = formtask.DefineTextForm(
	azureaks.InputEndTimeTaskID,
	priorityForQueryTimeGroup+5000,
	"End time",
	`The endtime of query. Please input it in the format of RFC3339
(example: 2006-01-02T15:04:05-07:00)`,
	func(b *coretask.Binder) formtask.TextFormSpec[time.Time] {
		timezoneShiftInput := coretask.Use(b, inspectioncore.TimeZoneShiftInputTaskID.Ref())
		return formtask.TextFormSpec[time.Time]{
			DefaultValue: func(ctx context.Context, previousValues []string) (string, error) {
				if len(previousValues) > 0 {
					return previousValues[0], nil
				}
				creationTime := khictx.MustGetValue(ctx, inspectioncore.InspectionCreationTime)
				return creationTime.In(timezoneShiftInput.Get(ctx)).Format(time.RFC3339), nil
			},
			Validator: func(ctx context.Context, value string) (string, error) {
				if _, err := common.ParseTime(value); err != nil {
					return "invalid time format. Please specify in the format of `2006-01-02T15:04:05-07:00`(RFC3339)", nil
				}
				return "", nil
			},
			Converter: func(ctx context.Context, value string) (time.Time, error) {
				return common.ParseTime(value)
			},
		}
	},
)

var inputDurationTask = formtask.DefineTextForm(
	azureaks.InputDurationTaskID,
	priorityForQueryTimeGroup+4000,
	"Duration",
	"The duration of time range to gather logs. Supported time units are `h`,`m` or `s`. (Example: `3h30m`)",
	func(b *coretask.Binder) formtask.TextFormSpec[time.Duration] {
		endTimeInput := coretask.Use(b, azureaks.InputEndTimeTaskID.Ref())
		return formtask.TextFormSpec[time.Duration]{
			DefaultValue: formtask.PreviousOrDefaultValue(func(ctx context.Context) (string, error) {
				return "1h", nil
			}),
			Suggestions: formtask.ConstantSuggestions("10m", "1h", "3h", "12h", "24h"),
			Validator: func(ctx context.Context, value string) (string, error) {
				duration, err := time.ParseDuration(value)
				if err != nil {
					return err.Error(), nil
				}
				if duration <= 0 {
					return "duration must be positive", nil
				}
				return "", nil
			},
			Converter: func(ctx context.Context, value string) (time.Duration, error) {
				return time.ParseDuration(value)
			},
			Hint: func(ctx context.Context, value string, convertedValue any) (string, inspectionmetadata.ParameterHintType, error) {
				endTime := endTimeInput.Get(ctx).UTC()
				startTime := endTime.Add(-convertedValue.(time.Duration))
				return fmt.Sprintf("Query range (UTC): %s ~ %s", startTime.Format(time.RFC3339), endTime.Format(time.RFC3339)), inspectionmetadata.Info, nil
			},
		}
	},
)

var inputStartTimeTask = inspectiontaskbase.DefineInspectionTask(azureaks.InputStartTimeTaskID, func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[time.Time] {
	endTimeInput := coretask.Use(b, azureaks.InputEndTimeTaskID.Ref())
	durationInput := coretask.Use(b, azureaks.InputDurationTaskID.Ref())
	return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (time.Time, error) {
		endTime := endTimeInput.Get(ctx)
		startTime := endTime.Add(-durationInput.Get(ctx))
		metadataSet := khictx.MustGetValue(ctx, inspectionmetadata.MapContextKey)
		header, found := typedmap.Get(metadataSet, inspectionmetadata.HeaderMetadataKey)
		if !found {
			return time.Time{}, fmt.Errorf("header metadata not found")
		}
		header.StartTimeUnixSeconds = startTime.Unix()
		header.EndTimeUnixSeconds = endTime.Unix()
		return startTime, nil
	}
})
