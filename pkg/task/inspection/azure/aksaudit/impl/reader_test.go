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
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"google.golang.org/protobuf/testing/protocmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	inspectiontest "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/test"
	tasktest "github.com/GoogleCloudPlatform/khi/pkg/core/task/test"
	"github.com/GoogleCloudPlatform/khi/pkg/server/upload"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/azure/aksaudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	ossk8s "github.com/GoogleCloudPlatform/khi/pkg/task/inspection/oss/k8s"
)

var pathAuditID = structured.CompileFieldPath("auditID")

// readLog is a comparable summary of a log returned by the reader task.
type readLog struct {
	AuditID   string
	Timestamp time.Time
}

// TestAuditLogFileReaderTask verifies that the reader converts AKS exports, keeps ResponseComplete events and sorts them by time.
func TestAuditLogFileReaderTask(t *testing.T) {
	testCases := []struct {
		desc     string
		taskMode inspectioncore.InspectionTaskModeType
		data     string
		want     []readLog
	}{
		// The dry run mode returns no log without reading the file.
		{
			desc:     "dry run mode returns empty list",
			taskMode: inspectioncore.TaskModeDryRun,
			data:     `[{"AuditId":"id-1","Stage":"ResponseComplete","StageReceivedTime":"2026-12-01T10:00:00Z"}]`,
			want:     nil,
		},
		// Formats can be mixed, other stages and events without a valid time are dropped, and the result is sorted by stage timestamp.
		{
			desc:     "mixed formats are filtered and sorted",
			taskMode: inspectioncore.TaskModeRun,
			data: `{"AuditId":"id-table","Stage":"ResponseComplete","StageReceivedTime":"2026-12-01T10:00:05Z"}
{"AuditId":"id-started","Stage":"ResponseStarted","StageReceivedTime":"2026-12-01T10:00:01Z"}
{"Category":"kube-audit","log_s":"{\"auditID\":\"id-diag\",\"stage\":\"ResponseComplete\",\"stageTimestamp\":\"2026-12-01T10:00:02Z\"}"}
{"AuditId":"id-no-time","Stage":"ResponseComplete"}
{"AuditId":"id-bad-time","Stage":"ResponseComplete","StageReceivedTime":"not-a-time"}
`,
			want: []readLog{
				{AuditID: "id-diag", Timestamp: time.Date(2026, 12, 1, 10, 0, 2, 0, time.UTC)},
				{AuditID: "id-table", Timestamp: time.Date(2026, 12, 1, 10, 0, 5, 0, time.UTC)},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())

			gotLogs, _, err := inspectiontest.Run(t, ctx, auditLogFileReaderTask, tc.taskMode, nil,
				tasktest.Given(aksaudit.InputAuditLogFilesFormTaskID.Ref(), upload.UploadResult{
					Status:        upload.UploadStatusCompleted,
					StoreProvider: &mockUploadStoreProvider{data: tc.data},
					Token:         &upload.DirectUploadToken{ID: "token-1"},
				}),
			)

			if err != nil {
				t.Fatalf("auditLogFileReaderTask returned unexpected error: %v", err)
			}
			var got []readLog
			for _, l := range gotLogs {
				got = append(got, readLog{AuditID: l.ReadStringOrDefault(pathAuditID, ""), Timestamp: l.Timestamp})
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("auditLogFileReaderTask mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestAuditLogFileReaderTaskOutputIsReadableByOSSExtractor verifies that a converted AKSAuditAdmin row is read by the shared audit log extractor.
func TestAuditLogFileReaderTaskOutputIsReadableByOSSExtractor(t *testing.T) {
	data := `[{"AuditId":"id-1","Stage":"ResponseComplete","Verb":"create","User":"{\"username\":\"test-user\"}",
"ObjectRef":"{\"resource\":\"pods\",\"namespace\":\"default\",\"name\":\"nginx\",\"apiVersion\":\"v1\"}",
"ResponseStatus":"{\"code\":201}","RequestUri":"/api/v1/namespaces/default/pods","StageReceivedTime":"2026-12-01T10:00:00Z"}]`
	ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
	want := k8saudit.K8sAuditLogFieldSet{
		OperationID:  "id-1",
		IsFirst:      true,
		IsLast:       true,
		Principal:    "test-user",
		StatusCode:   201,
		RequestURI:   "/api/v1/namespaces/default/pods",
		APIVersion:   "core/v1",
		PluralKind:   "pods",
		Namespace:    "default",
		ResourceName: "nginx",
		ClusterName:  "cluster",
		Verb:         k8saudit.VerbCreate,
	}

	gotLogs, _, err := inspectiontest.Run(t, ctx, auditLogFileReaderTask, inspectioncore.TaskModeRun, nil,
		tasktest.Given(aksaudit.InputAuditLogFilesFormTaskID.Ref(), upload.UploadResult{
			Status:        upload.UploadStatusCompleted,
			StoreProvider: &mockUploadStoreProvider{data: data},
			Token:         &upload.DirectUploadToken{ID: "token-1"},
		}),
	)

	if err != nil {
		t.Fatalf("auditLogFileReaderTask returned unexpected error: %v", err)
	}
	if len(gotLogs) != 1 {
		t.Fatalf("auditLogFileReaderTask returned %d logs, want 1", len(gotLogs))
	}
	got, err := ossk8s.ExtractOSSK8sAuditLog(gotLogs[0].NodeReader)
	if err != nil {
		t.Fatalf("ExtractOSSK8sAuditLog() unexpected error: %v", err)
	}
	opts := cmp.Options{
		cmpopts.IgnoreFields(k8saudit.K8sAuditLogFieldSet{}, "Request", "Response"),
		protocmp.Transform(),
	}
	if diff := cmp.Diff(want, *got, opts...); diff != "" {
		t.Errorf("ExtractOSSK8sAuditLog() mismatch (-want +got):\n%s", diff)
	}
}
