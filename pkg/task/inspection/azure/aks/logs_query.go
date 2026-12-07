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
	"context"
	"encoding/json"
	"fmt"

	"github.com/Azure/azure-sdk-for-go/sdk/monitor/query/azlogs"
)

// LogsQueryClient is the subset of azlogs.Client used by the AKS inspection.
type LogsQueryClient interface {
	// QueryWorkspace runs a KQL query against a Log Analytics workspace.
	QueryWorkspace(ctx context.Context, workspaceID string, body azlogs.QueryBody, options *azlogs.QueryWorkspaceOptions) (azlogs.QueryWorkspaceResponse, error)
}

var _ LogsQueryClient = (*azlogs.Client)(nil)

// ExtractAuditLogJSONs returns the audit event JSONs held in the AuditLog column of the query result.
// Top level null fields are removed because resource-specific tables return null for absent columns,
// while the audit log parsers expect absent fields.
func ExtractAuditLogJSONs(results azlogs.QueryResults) ([][]byte, error) {
	var auditLogs [][]byte
	for _, table := range results.Tables {
		columnIndex := -1
		for i, column := range table.Columns {
			if column.Name != nil && *column.Name == AuditLogColumnName {
				columnIndex = i
			}
		}
		if columnIndex < 0 {
			return nil, fmt.Errorf("column %s not found in the query result", AuditLogColumnName)
		}
		for _, row := range table.Rows {
			auditLog, err := normalizeAuditLogCell(row[columnIndex])
			if err != nil {
				return nil, err
			}
			if auditLog != nil {
				auditLogs = append(auditLogs, auditLog)
			}
		}
	}
	return auditLogs, nil
}

// normalizeAuditLogCell converts an AuditLog cell into a compact JSON object without top level null fields.
// It returns nil for an empty cell.
func normalizeAuditLogCell(cell any) ([]byte, error) {
	text, ok := cell.(string)
	if !ok || text == "" {
		return nil, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &fields); err != nil {
		return nil, fmt.Errorf("failed to parse an audit log as JSON object: %w", err)
	}
	for key, value := range fields {
		if string(value) == "null" {
			delete(fields, key)
		}
	}
	return json.Marshal(fields)
}
