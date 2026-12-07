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

package azureaks

import (
	"testing"

	"github.com/Azure/azure-sdk-for-go/sdk/monitor/query/azlogs"
	"github.com/google/go-cmp/cmp"
)

// TestExtractAuditLogJSONs verifies query results of both table modes are converted by the shared AKS converter.
func TestExtractAuditLogJSONs(t *testing.T) {
	columns := func(names ...string) []azlogs.Column {
		result := make([]azlogs.Column, 0, len(names))
		for i := range names {
			result = append(result, azlogs.Column{Name: &names[i]})
		}
		return result
	}
	testCases := []struct {
		name    string
		results azlogs.QueryResults
		want    []string
	}{
		// AKSAudit rows are reshaped; dynamic columns given as JSON strings are parsed and nulls are dropped.
		{
			name: "resource-specific row",
			results: azlogs.QueryResults{Tables: []azlogs.Table{{
				Columns: columns("AuditId", "Stage", "Verb", "ObjectRef", "RequestObject", "StageReceivedTime"),
				Rows:    []azlogs.Row{{"id-1", "ResponseComplete", "create", `{"resource":"pods"}`, nil, "2026-12-01T00:00:00Z"}},
			}}},
			want: []string{`{"apiVersion":"audit.k8s.io/v1","auditID":"id-1","kind":"Event","objectRef":{"resource":"pods"},"stage":"ResponseComplete","stageTimestamp":"2026-12-01T00:00:00Z","verb":"create"}`},
		},
		// A skipped response body is removed and the event is marked as truncated.
		{
			name: "skipped response",
			results: azlogs.QueryResults{Tables: []azlogs.Table{{
				Columns: columns("AuditId", "Stage", "Verb", "ResponseObject"),
				Rows:    []azlogs.Row{{"id-2", "ResponseComplete", "update", "skipped-too-big-size-object"}},
			}}},
			want: []string{`{"annotations":{"audit.k8s.io/truncated":"true"},"apiVersion":"audit.k8s.io/v1","auditID":"id-2","kind":"Event","stage":"ResponseComplete","verb":"update"}`},
		},
		// AzureDiagnostics rows pass the embedded log_s event through.
		{
			name: "AzureDiagnostics row",
			results: azlogs.QueryResults{Tables: []azlogs.Table{{
				Columns: columns("Category", "log_s"),
				Rows:    []azlogs.Row{{"kube-audit", `{"kind":"Event","apiVersion":"audit.k8s.io/v1","auditID":"id-3","stage":"ResponseComplete","verb":"delete"}`}},
			}}},
			want: []string{`{"apiVersion":"audit.k8s.io/v1","auditID":"id-3","kind":"Event","stage":"ResponseComplete","verb":"delete"}`},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExtractAuditLogJSONs(tc.results)

			if err != nil {
				t.Fatalf("ExtractAuditLogJSONs() returned unexpected error: %v", err)
			}
			var gotStrings []string
			for _, auditLog := range got {
				gotStrings = append(gotStrings, string(auditLog))
			}
			if diff := cmp.Diff(tc.want, gotStrings); diff != "" {
				t.Errorf("ExtractAuditLogJSONs() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
