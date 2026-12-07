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
)

const (
	// SourceTableAKSAuditAdmin is the resource-specific table without get/list audit events.
	SourceTableAKSAuditAdmin SourceTable = "AKSAuditAdmin"
	// SourceTableAKSAudit is the resource-specific table with all audit events.
	SourceTableAKSAudit SourceTable = "AKSAudit"
	// SourceTableAzureDiagnosticsKubeAuditAdmin is the AzureDiagnostics table filtered to the kube-audit-admin category.
	SourceTableAzureDiagnosticsKubeAuditAdmin SourceTable = "AzureDiagnostics:kube-audit-admin"
	// SourceTableAzureDiagnosticsKubeAudit is the AzureDiagnostics table filtered to the kube-audit category.
	SourceTableAzureDiagnosticsKubeAudit SourceTable = "AzureDiagnostics:kube-audit"
)

// AllSourceTables lists every supported source table in the order shown to users.
var AllSourceTables = []SourceTable{
	SourceTableAKSAuditAdmin,
	SourceTableAKSAudit,
	SourceTableAzureDiagnosticsKubeAuditAdmin,
	SourceTableAzureDiagnosticsKubeAudit,
}

// SourceTable identifies the Log Analytics table (and category) holding kube-apiserver audit logs of AKS.
// AKS diagnostic settings write logs either to resource-specific tables (AKSAudit, AKSAuditAdmin)
// or to the legacy AzureDiagnostics table depending on the destination table mode.
type SourceTable string

// ParseSourceTable converts a user input into a SourceTable.
func ParseSourceTable(value string) (SourceTable, error) {
	trimmed := strings.TrimSpace(value)
	for _, table := range AllSourceTables {
		if strings.EqualFold(string(table), trimmed) {
			return table, nil
		}
	}
	names := make([]string, 0, len(AllSourceTables))
	for _, table := range AllSourceTables {
		names = append(names, string(table))
	}
	return "", fmt.Errorf("unsupported source table %q. Supported values are: %s", value, strings.Join(names, ", "))
}

// IsResourceSpecific returns true when the table is a resource-specific AKS table (AKSAudit or AKSAuditAdmin).
func (s SourceTable) IsResourceSpecific() bool {
	return s == SourceTableAKSAudit || s == SourceTableAKSAuditAdmin
}

// azureDiagnosticsCategory returns the Category value used in AzureDiagnostics for the table.
func (s SourceTable) azureDiagnosticsCategory() string {
	_, category, _ := strings.Cut(string(s), ":")
	return category
}
