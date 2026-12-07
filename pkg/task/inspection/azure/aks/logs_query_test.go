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

// TestExtractAuditLogJSONs verifies AuditLog cells are extracted and top level nulls are removed.
func TestExtractAuditLogJSONs(t *testing.T) {
	otherColumn := "TimeGenerated"
	auditLogColumn := AuditLogColumnName
	testCases := []struct {
		name    string
		results azlogs.QueryResults
		want    []string
		wantErr bool
	}{
		// Null fields from absent AKSAudit columns are removed and empty cells are skipped.
		{
			name: "removes nulls",
			results: azlogs.QueryResults{Tables: []azlogs.Table{{
				Columns: []azlogs.Column{{Name: &otherColumn}, {Name: &auditLogColumn}},
				Rows: []azlogs.Row{
					{"2026-12-01T00:00:00Z", `{"verb":"create","requestObject":null,"objectRef":{"name":null}}`},
					{"2026-12-01T00:00:01Z", ""},
				},
			}}},
			want: []string{`{"objectRef":{"name":null},"verb":"create"}`},
		},
		// A skipped response body is removed and the log is marked as truncated, keeping existing annotations.
		{
			name: "skipped response",
			results: azlogs.QueryResults{Tables: []azlogs.Table{{
				Columns: []azlogs.Column{{Name: &auditLogColumn}},
				Rows: []azlogs.Row{
					{`{"verb":"update","requestObject":{"kind":"Pod"},"responseObject":"skipped-too-big-size-object","annotations":{"a":"b"}}`},
				},
			}}},
			want: []string{`{"annotations":{"a":"b","audit.k8s.io/truncated":"true"},"requestObject":{"kind":"Pod"},"verb":"update"}`},
		},
		// A skipped request body with a full response body only drops the request body.
		{
			name: "skipped request with response",
			results: azlogs.QueryResults{Tables: []azlogs.Table{{
				Columns: []azlogs.Column{{Name: &auditLogColumn}},
				Rows: []azlogs.Row{
					{`{"verb":"update","requestObject":"skipped-too-big-size-object","responseObject":{"kind":"Pod"}}`},
				},
			}}},
			want: []string{`{"responseObject":{"kind":"Pod"},"verb":"update"}`},
		},
		// A skipped request body without a response body marks the log as truncated.
		{
			name: "skipped request without response",
			results: azlogs.QueryResults{Tables: []azlogs.Table{{
				Columns: []azlogs.Column{{Name: &auditLogColumn}},
				Rows: []azlogs.Row{
					{`{"verb":"patch","requestObject":"skipped-too-big-size-object"}`},
				},
			}}},
			want: []string{`{"annotations":{"audit.k8s.io/truncated":"true"},"verb":"patch"}`},
		},
		// Missing AuditLog column is an error.
		{
			name: "missing column",
			results: azlogs.QueryResults{Tables: []azlogs.Table{{
				Columns: []azlogs.Column{{Name: &otherColumn}},
			}}},
			wantErr: true,
		},
		// A cell that is not a JSON object is an error.
		{
			name: "invalid json",
			results: azlogs.QueryResults{Tables: []azlogs.Table{{
				Columns: []azlogs.Column{{Name: &auditLogColumn}},
				Rows:    []azlogs.Row{{"not json"}},
			}}},
			wantErr: true,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExtractAuditLogJSONs(tc.results)

			if (err != nil) != tc.wantErr {
				t.Fatalf("ExtractAuditLogJSONs() error = %v, wantErr %v", err, tc.wantErr)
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
