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
)

// TestParseSourceTable verifies user inputs are converted to SourceTable values.
func TestParseSourceTable(t *testing.T) {
	testCases := []struct {
		name    string
		input   string
		want    SourceTable
		wantErr bool
	}{
		// Exact table name is accepted.
		{
			name:  "exact",
			input: "AKSAudit",
			want:  SourceTableAKSAudit,
		},
		// Case and surrounding spaces are ignored.
		{
			name:  "case insensitive",
			input: " azurediagnostics:kube-audit-admin ",
			want:  SourceTableAzureDiagnosticsKubeAuditAdmin,
		},
		// Unknown table is rejected.
		{
			name:    "unknown",
			input:   "ContainerLogV2",
			wantErr: true,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseSourceTable(tc.input)

			if (err != nil) != tc.wantErr {
				t.Fatalf("ParseSourceTable() error = %v, wantErr %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("ParseSourceTable() = %q, want %q", got, tc.want)
			}
		})
	}
}
