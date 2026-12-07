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
	"fmt"
	"strings"
	"time"
)

// aksAuditColumns are the AKSAudit / AKSAuditAdmin columns that aksaudit.ConvertAKSAuditTableRow reads.
var aksAuditColumns = []string{
	"Level", "AuditId", "Stage", "RequestUri", "Verb", "User", "SourceIps", "UserAgent", "ObjectRef",
	"ResponseStatus", "RequestObject", "ResponseObject", "RequestReceivedTime", "StageReceivedTime", "Annotations", "TimeGenerated",
}

// AuditLogQuery holds the parameters of a KQL query for AKS audit logs.
type AuditLogQuery struct {
	// Table is the source table of the audit logs.
	Table SourceTable
	// ClusterName is the AKS cluster name matched against the tail of _ResourceId.
	ClusterName string
	// StartTime is the inclusive start of the TimeGenerated range.
	StartTime time.Time
	// EndTime is the exclusive end of the TimeGenerated range.
	EndTime time.Time
}

// BuildKQL returns the KQL text whose result rows aksaudit.ConvertAKSAuditLogFile can convert into audit.k8s.io/v1 Events:
// AKSAudit columns for resource-specific tables, or Category and log_s for AzureDiagnostics.
// Only ResponseComplete events of non read-only verbs are returned because the downstream parsers ignore the others.
func (q AuditLogQuery) BuildKQL() string {
	resourceIDSuffix := "/providers/microsoft.containerservice/managedclusters/" + strings.ToLower(q.ClusterName)
	timeFilter := fmt.Sprintf("| where TimeGenerated >= datetime(%s) and TimeGenerated < datetime(%s)",
		q.StartTime.UTC().Format(time.RFC3339Nano), q.EndTime.UTC().Format(time.RFC3339Nano))
	resourceFilter := fmt.Sprintf("| where _ResourceId endswith %s", kqlStringLiteral(resourceIDSuffix))
	if q.Table.IsResourceSpecific() {
		return strings.Join([]string{
			string(q.Table),
			timeFilter,
			resourceFilter,
			`| where Stage == "ResponseComplete"`,
			`| where Verb !in ("get", "list", "watch")`,
			"| project " + strings.Join(aksAuditColumns, ", "),
		}, "\n")
	}
	return strings.Join([]string{
		"AzureDiagnostics",
		timeFilter,
		fmt.Sprintf("| where Category == %s", kqlStringLiteral(q.Table.azureDiagnosticsCategory())),
		resourceFilter,
		"| extend AuditEvent = parse_json(log_s)",
		`| where tostring(AuditEvent.stage) == "ResponseComplete"`,
		`| where tostring(AuditEvent.verb) !in ("get", "list", "watch")`,
		"| project Category, log_s",
	}, "\n")
}

// kqlStringLiteral quotes a value as a KQL string literal.
func kqlStringLiteral(value string) string {
	escaped := strings.ReplaceAll(value, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}
