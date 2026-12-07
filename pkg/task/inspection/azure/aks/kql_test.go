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
	"time"

	"github.com/google/go-cmp/cmp"
)

// TestAuditLogQueryBuildKQL verifies the KQL text generated for each source table.
func TestAuditLogQueryBuildKQL(t *testing.T) {
	startTime := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	endTime := time.Date(2026, 12, 1, 0, 10, 0, 0, time.FixedZone("JST", 9*3600)).Add(9 * time.Hour)
	testCases := []struct {
		name  string
		query AuditLogQuery
		want  string
	}{
		// Resource-specific tables reconstruct an audit event from columns with bag_pack.
		{
			name: "AKSAuditAdmin",
			query: AuditLogQuery{
				Table:       SourceTableAKSAuditAdmin,
				ClusterName: "My-Cluster",
				StartTime:   startTime,
				EndTime:     endTime,
			},
			want: `AKSAuditAdmin
| where TimeGenerated >= datetime(2026-12-01T00:00:00Z) and TimeGenerated < datetime(2026-12-01T00:10:00Z)
| where _ResourceId endswith "/providers/microsoft.containerservice/managedclusters/my-cluster"
| where Stage == "ResponseComplete"
| where Verb !in ("get", "list", "watch")
| project AuditLog = tostring(bag_pack("kind", "Event", "apiVersion", "audit.k8s.io/v1", "auditID", AuditId, "level", Level, "stage", Stage, "requestURI", RequestUri, "verb", Verb, "user", User, "sourceIPs", SourceIps, "userAgent", UserAgent, "objectRef", ObjectRef, "responseStatus", ResponseStatus, "requestObject", RequestObject, "responseObject", ResponseObject, "requestReceivedTimestamp", RequestReceivedTime, "stageTimestamp", StageReceivedTime, "annotations", Annotations))`,
		},
		// AzureDiagnostics passes log_s through and filters by category.
		{
			name: "AzureDiagnostics kube-audit",
			query: AuditLogQuery{
				Table:       SourceTableAzureDiagnosticsKubeAudit,
				ClusterName: "aks1",
				StartTime:   startTime,
				EndTime:     endTime,
			},
			want: `AzureDiagnostics
| where TimeGenerated >= datetime(2026-12-01T00:00:00Z) and TimeGenerated < datetime(2026-12-01T00:10:00Z)
| where Category == "kube-audit"
| where _ResourceId endswith "/providers/microsoft.containerservice/managedclusters/aks1"
| extend AuditEvent = parse_json(log_s)
| where tostring(AuditEvent.stage) == "ResponseComplete"
| where tostring(AuditEvent.verb) !in ("get", "list", "watch")
| project AuditLog = log_s`,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.query.BuildKQL()

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("BuildKQL() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestKQLStringLiteral verifies quotes and backslashes are escaped.
func TestKQLStringLiteral(t *testing.T) {
	got := kqlStringLiteral(`a"b\c`)

	want := `"a\"b\\c"`
	if got != want {
		t.Errorf("kqlStringLiteral() = %s, want %s", got, want)
	}
}
