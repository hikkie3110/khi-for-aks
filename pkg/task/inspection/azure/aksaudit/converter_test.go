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
	"testing"

	"github.com/google/go-cmp/cmp"
)

// convertedFile is a comparable form of ConvertResult.
type convertedFile struct {
	Events         []string
	SkippedRecords int
}

// TestConvertAKSAuditLogFile verifies that every supported AKS export format is converted into kube-apiserver audit events.
func TestConvertAKSAuditLogFile(t *testing.T) {
	testCases := []struct {
		desc  string
		input string
		want  convertedFile
	}{
		// Raw kube-apiserver audit events in JSON Lines are kept as they are.
		{
			desc: "raw audit events in JSON Lines",
			input: `{"kind":"Event","apiVersion":"audit.k8s.io/v1","auditID":"id-1","stage":"ResponseComplete","verb":"create"}

{"kind":"Event","apiVersion":"audit.k8s.io/v1","auditID":"id-2","stage":"ResponseStarted","verb":"watch"}
`,
			want: convertedFile{
				Events: []string{
					`{"apiVersion":"audit.k8s.io/v1","auditID":"id-1","kind":"Event","stage":"ResponseComplete","verb":"create"}`,
					`{"apiVersion":"audit.k8s.io/v1","auditID":"id-2","kind":"Event","stage":"ResponseStarted","verb":"watch"}`,
				},
			},
		},
		// A row of the AKSAuditAdmin table with dynamic columns as objects is mapped to the audit event fields.
		{
			desc: "AKSAuditAdmin row with object columns",
			input: `{"TimeGenerated":"2026-12-01T10:00:01Z","Type":"AKSAuditAdmin","Level":"RequestResponse","AuditId":"id-1","Stage":"ResponseComplete",
"RequestUri":"/api/v1/namespaces/default/pods","Verb":"create","User":{"username":"test-user"},"SourceIps":["192.0.2.1"],"UserAgent":"kubectl",
"ObjectRef":{"resource":"pods","namespace":"default","name":"nginx","apiVersion":"v1"},"ResponseStatus":{"code":201},
"RequestReceivedTime":"2026-12-01T10:00:00.5Z","StageReceivedTime":"2026-12-01T10:00:00.9Z","PodName":"kube-apiserver-1","_ResourceId":"/subscriptions/123456789/resourceGroups/test-rg/providers/Microsoft.ContainerService/managedClusters/test-cluster"}`,
			want: convertedFile{
				Events: []string{
					`{"apiVersion":"audit.k8s.io/v1","auditID":"id-1","kind":"Event","level":"RequestResponse","objectRef":{"apiVersion":"v1","name":"nginx","namespace":"default","resource":"pods"},"requestReceivedTimestamp":"2026-12-01T10:00:00.5Z","requestURI":"/api/v1/namespaces/default/pods","responseStatus":{"code":201},"sourceIPs":["192.0.2.1"],"stage":"ResponseComplete","stageTimestamp":"2026-12-01T10:00:00.9Z","user":{"username":"test-user"},"userAgent":"kubectl","verb":"create"}`,
				},
			},
		},
		// A JSON array of AKSAudit rows with dynamic columns serialized as strings, as `az monitor log-analytics query` prints them.
		{
			desc: "az CLI JSON array with string dynamic columns",
			input: `[
  {"AuditId":"id-1","Stage":"ResponseComplete","Verb":"delete","ObjectRef":"{\"resource\":\"pods\",\"name\":\"nginx\"}","ResponseStatus":"{\"code\":200}","User":"","StageReceivedTime":"","TimeGenerated":"2026-12-01T10:00:02Z","TableName":"PrimaryResult"}
]`,
			want: convertedFile{
				Events: []string{
					`{"apiVersion":"audit.k8s.io/v1","auditID":"id-1","kind":"Event","objectRef":{"name":"nginx","resource":"pods"},"responseStatus":{"code":200},"stage":"ResponseComplete","stageTimestamp":"2026-12-01T10:00:02Z","verb":"delete"}`,
				},
			},
		},
		// Objects that AKS omitted because they were too large are dropped and the event is marked as truncated.
		{
			desc:  "too big objects are marked as truncated",
			input: `{"AuditId":"id-1","Stage":"ResponseComplete","Verb":"update","RequestObject":"skipped-too-big-size-object","ResponseObject":"skipped-too-big-size-object","Annotations":{"authorization.k8s.io/decision":"allow"},"StageReceivedTime":"2026-12-01T10:00:00Z"}`,
			want: convertedFile{
				Events: []string{
					`{"annotations":{"audit.k8s.io/truncated":"true","authorization.k8s.io/decision":"allow"},"apiVersion":"audit.k8s.io/v1","auditID":"id-1","kind":"Event","stage":"ResponseComplete","stageTimestamp":"2026-12-01T10:00:00Z","verb":"update"}`,
				},
			},
		},
		// An oversized request does not mark the event as truncated when the response holds the resource.
		{
			desc:  "too big request with intact response is not truncated",
			input: `{"AuditId":"id-1","Stage":"ResponseComplete","Verb":"update","RequestObject":"skipped-too-big-size-object","ResponseObject":{"apiVersion":"v1","kind":"ConfigMap"},"StageReceivedTime":"2026-12-01T10:00:00Z"}`,
			want: convertedFile{
				Events: []string{
					`{"apiVersion":"audit.k8s.io/v1","auditID":"id-1","kind":"Event","responseObject":{"apiVersion":"v1","kind":"ConfigMap"},"stage":"ResponseComplete","stageTimestamp":"2026-12-01T10:00:00Z","verb":"update"}`,
				},
			},
		},
		// An oversized request marks the event as truncated when the response is a Status, because the resource would be read from the request.
		{
			desc:  "too big request with Status response is truncated",
			input: `{"AuditId":"id-1","Stage":"ResponseComplete","Verb":"patch","RequestObject":"skipped-too-big-size-object","ResponseObject":{"apiVersion":"v1","kind":"Status"},"StageReceivedTime":"2026-12-01T10:00:00Z"}`,
			want: convertedFile{
				Events: []string{
					`{"annotations":{"audit.k8s.io/truncated":"true"},"apiVersion":"audit.k8s.io/v1","auditID":"id-1","kind":"Event","responseObject":{"apiVersion":"v1","kind":"Status"},"stage":"ResponseComplete","stageTimestamp":"2026-12-01T10:00:00Z","verb":"patch"}`,
				},
			},
		},
		// Placeholders of oversized objects are removed from embedded raw events as well.
		{
			desc:  "too big response in AzureDiagnostics log_s is truncated",
			input: `{"Category":"kube-audit","log_s":"{\"kind\":\"Event\",\"auditID\":\"id-1\",\"stage\":\"ResponseComplete\",\"requestObject\":{\"kind\":\"Pod\"},\"responseObject\":\"skipped-too-big-size-object\"}"}`,
			want: convertedFile{
				Events: []string{
					`{"annotations":{"audit.k8s.io/truncated":"true"},"apiVersion":"audit.k8s.io/v1","auditID":"id-1","kind":"Event","requestObject":{"kind":"Pod"},"stage":"ResponseComplete"}`,
				},
			},
		},
		// The table format of the Log Analytics query REST API is read by its column names.
		{
			desc: "Log Analytics query API tables",
			input: `{"tables":[{"name":"PrimaryResult","columns":[{"name":"AuditId","type":"string"},{"name":"Stage","type":"string"},{"name":"Verb","type":"string"},{"name":"ObjectRef","type":"dynamic"},{"name":"StageReceivedTime","type":"datetime"}],
"rows":[["id-1","ResponseComplete","patch","{\"resource\":\"deployments\",\"apiGroup\":\"apps\"}","2026-12-01T10:00:00Z"],"not-a-row"]}]}`,
			want: convertedFile{
				Events: []string{
					`{"apiVersion":"audit.k8s.io/v1","auditID":"id-1","kind":"Event","objectRef":{"apiGroup":"apps","resource":"deployments"},"stage":"ResponseComplete","stageTimestamp":"2026-12-01T10:00:00Z","verb":"patch"}`,
				},
				SkippedRecords: 1,
			},
		},
		// AzureDiagnostics rows hold the audit event in log_s and rows of other categories are skipped.
		{
			desc: "AzureDiagnostics rows",
			input: `{"Category":"kube-audit","log_s":"{\"kind\":\"Event\",\"auditID\":\"id-1\",\"stage\":\"ResponseComplete\",\"responseStatus\":{\"code\":200}}"}
{"Category":"kube-apiserver","log_s":"I1201 10:00:00.000000 1 trace.go:236] Trace"}
{"Category":"kube-audit-admin","log_s":"not json"}`,
			want: convertedFile{
				Events: []string{
					`{"apiVersion":"audit.k8s.io/v1","auditID":"id-1","kind":"Event","responseStatus":{"code":200},"stage":"ResponseComplete"}`,
				},
				SkippedRecords: 2,
			},
		},
		// Diagnostic setting archives wrap records holding the audit event in properties.log, and a missing kind is filled for the shared filters.
		{
			desc: "diagnostic setting archive records",
			input: `{"records":[
  {"time":"2026-12-01T10:00:00Z","category":"kube-audit-admin","operationName":"Microsoft.ContainerService/managedClusters/diagnosticLogs/Read","properties":{"log":"{\"auditID\":\"id-1\",\"stage\":\"ResponseComplete\"}","stream":"stdout","pod":"kube-apiserver-1"}},
  {"time":"2026-12-01T10:00:00Z","category":"guard","properties":{"log":"guard log"}}
]}`,
			want: convertedFile{
				Events: []string{
					`{"apiVersion":"audit.k8s.io/v1","auditID":"id-1","kind":"Event","stage":"ResponseComplete"}`,
				},
				SkippedRecords: 1,
			},
		},
		// Values that are neither audit events nor known wrappers are counted as skipped.
		{
			desc:  "unknown values",
			input: `{"foo":"bar"} 123 "text"`,
			want: convertedFile{
				SkippedRecords: 3,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			result, err := ConvertAKSAuditLogFile([]byte(tc.input))

			if err != nil {
				t.Fatalf("ConvertAKSAuditLogFile() unexpected error: %v", err)
			}
			got := convertedFile{SkippedRecords: result.SkippedRecords}
			for _, event := range result.Events {
				got.Events = append(got.Events, string(event))
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ConvertAKSAuditLogFile() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestConvertAKSAuditLogFileInvalidJSON verifies that a file that is not JSON is rejected.
func TestConvertAKSAuditLogFileInvalidJSON(t *testing.T) {
	_, err := ConvertAKSAuditLogFile([]byte(`{"AuditId":"id-1"}
TimeGenerated,AuditId
`))

	if err == nil {
		t.Errorf("ConvertAKSAuditLogFile() returned no error for a CSV body")
	}
}
