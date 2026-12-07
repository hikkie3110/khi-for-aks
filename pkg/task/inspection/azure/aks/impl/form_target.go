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

package azureaks_impl

import (
	"context"
	"regexp"
	"strings"

	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/formtask"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	azureaks "github.com/GoogleCloudPlatform/khi/pkg/task/inspection/azure/aks"
)

const (
	priorityForResourceIdentifierGroup = 40000
	priorityForQueryTimeGroup          = 50000
)

var (
	workspaceIDValidator = regexp.MustCompile(`^\s*[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\s*$`)
	clusterNameValidator = regexp.MustCompile(`^\s*[0-9A-Za-z][0-9A-Za-z_-]{0,62}\s*$`)
)

var inputWorkspaceIDTask = formtask.DefineTextForm(
	azureaks.InputWorkspaceIDTaskID,
	priorityForResourceIdentifierGroup+5000,
	"Log Analytics workspace ID",
	"The workspace ID (GUID) of the Log Analytics workspace receiving the AKS diagnostic logs. It is shown as `Workspace ID` on the workspace overview page.",
	func(b *coretask.Binder) formtask.TextFormSpec[string] {
		return formtask.TextFormSpec[string]{
			ValidationTiming: inspectionmetadata.Blur,
			DefaultValue:     previousOrEmpty,
			Validator: func(ctx context.Context, value string) (string, error) {
				if !workspaceIDValidator.MatchString(value) {
					return "Workspace ID must be a GUID like `00000000-0000-0000-0000-000000000000`", nil
				}
				return "", nil
			},
			Converter: trimSpaceConverter,
		}
	},
)

var inputClusterNameTask = formtask.DefineTextForm(
	azureaks.InputClusterNameTaskID,
	priorityForResourceIdentifierGroup+4000,
	"Cluster name",
	"The name of the AKS cluster. Logs are matched with the end of `_ResourceId`, so clusters with the same name in other resource groups sending logs to the same workspace are also included.",
	func(b *coretask.Binder) formtask.TextFormSpec[string] {
		return formtask.TextFormSpec[string]{
			ValidationTiming: inspectionmetadata.Blur,
			DefaultValue:     previousOrEmpty,
			Validator: func(ctx context.Context, value string) (string, error) {
				if !clusterNameValidator.MatchString(value) {
					return "Cluster name must be 1-63 characters of letters, digits, `-` or `_` starting with a letter or digit", nil
				}
				return "", nil
			},
			Converter: trimSpaceConverter,
		}
	},
)

var inputSourceTableTask = formtask.DefineTextForm(
	azureaks.InputSourceTableTaskID,
	priorityForResourceIdentifierGroup+3000,
	"Audit log table",
	"The table storing kube-apiserver audit logs. Use `AKSAuditAdmin` or `AKSAudit` for the resource-specific destination mode, or `AzureDiagnostics:kube-audit-admin` / `AzureDiagnostics:kube-audit` for the Azure diagnostics mode. `*Admin` variants exclude get/list events and are cheaper to query. The table must use the Analytics plan (Basic and Auxiliary plans are not supported yet).",
	func(b *coretask.Binder) formtask.TextFormSpec[azureaks.SourceTable] {
		suggestions := make([]string, 0, len(azureaks.AllSourceTables))
		for _, table := range azureaks.AllSourceTables {
			suggestions = append(suggestions, string(table))
		}
		return formtask.TextFormSpec[azureaks.SourceTable]{
			DefaultValue: formtask.PreviousOrDefaultValue(func(ctx context.Context) (string, error) {
				return string(azureaks.SourceTableAKSAuditAdmin), nil
			}),
			Suggestions: formtask.ConstantSuggestions(suggestions...),
			Validator: func(ctx context.Context, value string) (string, error) {
				if _, err := azureaks.ParseSourceTable(value); err != nil {
					return err.Error(), nil
				}
				return "", nil
			},
			Converter: func(ctx context.Context, value string) (azureaks.SourceTable, error) {
				return azureaks.ParseSourceTable(value)
			},
		}
	},
)

func previousOrEmpty(ctx context.Context, previousValues []string) (string, error) {
	if len(previousValues) > 0 {
		return previousValues[0], nil
	}
	return "", nil
}

func trimSpaceConverter(ctx context.Context, value string) (string, error) {
	return strings.TrimSpace(value), nil
}
