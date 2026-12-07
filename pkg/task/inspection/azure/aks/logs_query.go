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

	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/azure/aksaudit"
)

var _ LogsQueryClient = (*azlogs.Client)(nil)

// LogsQueryClient is the subset of azlogs.Client used by the AKS inspection.
type LogsQueryClient interface {
	// QueryWorkspace runs a KQL query against a Log Analytics workspace.
	QueryWorkspace(ctx context.Context, workspaceID string, body azlogs.QueryBody, options *azlogs.QueryWorkspaceOptions) (azlogs.QueryWorkspaceResponse, error)
}

// ExtractAuditLogJSONs converts the query result into audit.k8s.io/v1 Event JSONs.
// The tables are re-serialized in the Log Analytics query REST API format and passed to aksaudit.ConvertAKSAuditLogFile,
// so the AKS file inspection and this inspection share one reshaping path (dynamic columns, oversized object placeholders, log_s).
func ExtractAuditLogJSONs(results azlogs.QueryResults) ([][]byte, error) {
	type restColumn struct {
		Name string `json:"name"`
	}
	type restTable struct {
		Columns []restColumn `json:"columns"`
		Rows    []azlogs.Row `json:"rows"`
	}
	tables := make([]restTable, 0, len(results.Tables))
	for _, table := range results.Tables {
		columns := make([]restColumn, 0, len(table.Columns))
		for _, column := range table.Columns {
			name := ""
			if column.Name != nil {
				name = *column.Name
			}
			columns = append(columns, restColumn{Name: name})
		}
		tables = append(tables, restTable{Columns: columns, Rows: table.Rows})
	}
	serialized, err := json.Marshal(map[string]any{"tables": tables})
	if err != nil {
		return nil, fmt.Errorf("failed to serialize the query result: %w", err)
	}
	converted, err := aksaudit.ConvertAKSAuditLogFile(serialized)
	if err != nil {
		return nil, err
	}
	return converted.Events, nil
}
