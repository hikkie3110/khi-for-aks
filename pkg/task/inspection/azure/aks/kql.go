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

// AuditLogColumnName is the column name of the query result holding one kube-apiserver audit event as JSON.
const AuditLogColumnName = "AuditLog"

// auditEventFieldsFromAKSAuditColumns maps audit.k8s.io/v1 Event fields to AKSAudit / AKSAuditAdmin columns.
// AKSAudit has no stageTimestamp column; StageReceivedTime is the closest equivalent.
var auditEventFieldsFromAKSAuditColumns = [][2]string{
	{"auditID", "AuditId"},
	{"level", "Level"},
	{"stage", "Stage"},
	{"requestURI", "RequestUri"},
	{"verb", "Verb"},
	{"user", "User"},
	{"sourceIPs", "SourceIps"},
	{"userAgent", "UserAgent"},
	{"objectRef", "ObjectRef"},
	{"responseStatus", "ResponseStatus"},
	{"requestObject", "RequestObject"},
	{"responseObject", "ResponseObject"},
	{"requestReceivedTimestamp", "RequestReceivedTime"},
	{"stageTimestamp", "StageReceivedTime"},
	{"annotations", "Annotations"},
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

// BuildKQL returns the KQL text that yields one AuditLog column containing an audit.k8s.io/v1 Event JSON per row.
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
			fmt.Sprintf("| project %s = tostring(%s)", AuditLogColumnName, aksAuditBagPackExpression()),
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
		fmt.Sprintf("| project %s = log_s", AuditLogColumnName),
	}, "\n")
}

// aksAuditBagPackExpression builds a bag_pack expression reconstructing an audit event from AKSAudit columns.
func aksAuditBagPackExpression() string {
	args := []string{`"kind", "Event"`, `"apiVersion", "audit.k8s.io/v1"`}
	for _, field := range auditEventFieldsFromAKSAuditColumns {
		args = append(args, fmt.Sprintf("%s, %s", kqlStringLiteral(field[0]), field[1]))
	}
	return "bag_pack(" + strings.Join(args, ", ") + ")"
}

// kqlStringLiteral quotes a value as a KQL string literal.
func kqlStringLiteral(value string) string {
	escaped := strings.ReplaceAll(value, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}
