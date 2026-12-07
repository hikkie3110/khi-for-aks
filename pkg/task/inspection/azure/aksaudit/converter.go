// Copyright 2025 Google LLC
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

package aksaudit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// The following names are assumptions based on the Azure Monitor documentation as of 2026-12.
// See https://learn.microsoft.com/azure/azure-monitor/reference/tables/aksauditadmin and
// https://learn.microsoft.com/azure/aks/monitor-aks-reference for the source formats.
const (
	// categoryKubeAudit is the diagnostic log category containing every kube-apiserver audit event.
	categoryKubeAudit = "kube-audit"
	// categoryKubeAuditAdmin is the diagnostic log category containing audit events except get and list.
	categoryKubeAuditAdmin = "kube-audit-admin"
	// skippedTooBigObject is the value AKS writes in RequestObject or ResponseObject when the object is too large.
	skippedTooBigObject = "skipped-too-big-size-object"
	// annotationTruncated is the audit annotation KHI reads to know that a request or response object is missing.
	annotationTruncated = "audit.k8s.io/truncated"
)

// aksAuditTableColumns maps the columns of the AKSAudit and AKSAuditAdmin tables to the fields of a kube-apiserver audit event.
var aksAuditTableColumns = []struct {
	column  string
	field   string
	dynamic bool
}{
	{column: "Level", field: "level"},
	{column: "AuditId", field: "auditID"},
	{column: "Stage", field: "stage"},
	{column: "RequestUri", field: "requestURI"},
	{column: "Verb", field: "verb"},
	{column: "User", field: "user", dynamic: true},
	{column: "ImpersonatedUser", field: "impersonatedUser", dynamic: true},
	{column: "SourceIps", field: "sourceIPs", dynamic: true},
	{column: "UserAgent", field: "userAgent"},
	{column: "ObjectRef", field: "objectRef", dynamic: true},
	{column: "ResponseStatus", field: "responseStatus", dynamic: true},
	{column: "RequestObject", field: "requestObject", dynamic: true},
	{column: "ResponseObject", field: "responseObject", dynamic: true},
	{column: "RequestReceivedTime", field: "requestReceivedTimestamp"},
	{column: "StageReceivedTime", field: "stageTimestamp"},
	{column: "Annotations", field: "annotations", dynamic: true},
}

// ConvertResult is the result of converting an AKS audit log export file.
type ConvertResult struct {
	// Events are the kube-apiserver audit events found in the file, each one serialized as a JSON object.
	Events [][]byte
	// SkippedRecords is the count of records that are not kube-apiserver audit events, such as records of other diagnostic categories.
	SkippedRecords int
}

type converter struct {
	result *ConvertResult
}

// ConvertAKSAuditLogFile reads AKS audit log export data and returns the kube-apiserver audit events found in it.
// The data is a sequence of JSON values: JSON Lines, a JSON array, or a single pretty-printed document.
// Each value can be any of the following formats, and they can be mixed in a file:
//   - A row of the AKSAudit or AKSAuditAdmin table in Log Analytics (for example the output of `az monitor log-analytics query`).
//   - A response of the Log Analytics query REST API (`{"tables":[{"columns":[...],"rows":[...]}]}`).
//   - A row of the AzureDiagnostics table, holding the audit event as a JSON string in `log_s`.
//   - A record that a diagnostic setting writes to a storage account or an event hub, holding the audit event as a JSON string in `properties.log`, optionally wrapped in `{"records":[...]}`.
//   - A raw kube-apiserver audit event.
func ConvertAKSAuditLogFile(data []byte) (*ConvertResult, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	c := &converter{result: &ConvertResult{}}
	for {
		var value any
		err := decoder.Decode(&value)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("invalid JSON at byte offset %d: %w", decoder.InputOffset(), err)
		}
		if err := c.visit(value); err != nil {
			return nil, err
		}
	}
	return c.result, nil
}

// ConvertAKSAuditTableRow converts a row of the AKSAudit or AKSAuditAdmin table, keyed by column names, into a kube-apiserver audit event.
// Dynamic columns can be objects or JSON strings. The result can be serialized with encoding/json.
func ConvertAKSAuditTableRow(row map[string]any) map[string]any {
	event := map[string]any{}
	for _, column := range aksAuditTableColumns {
		if value := readAKSAuditTableColumn(row, column.column, column.dynamic); value != nil {
			event[column.field] = value
		}
	}
	if _, found := event["stageTimestamp"]; !found {
		if timeGenerated, ok := row["TimeGenerated"].(string); ok && timeGenerated != "" {
			event["stageTimestamp"] = timeGenerated
		}
	}
	normalizeAuditEvent(event)
	return event
}

func (c *converter) visit(value any) error {
	switch v := value.(type) {
	case []any:
		for _, element := range v {
			if err := c.visit(element); err != nil {
				return err
			}
		}
		return nil
	case map[string]any:
		return c.visitObject(v)
	default:
		c.result.SkippedRecords++
		return nil
	}
}

func (c *converter) visitObject(obj map[string]any) error {
	if tables, ok := obj["tables"].([]any); ok {
		return c.visitQueryAPITables(tables)
	}
	if records, ok := obj["records"].([]any); ok {
		return c.visit(records)
	}
	if isRawAuditEvent(obj) {
		return c.emit(obj)
	}
	if !isAuditCategory(obj) {
		c.result.SkippedRecords++
		return nil
	}
	if properties, ok := obj["properties"].(map[string]any); ok {
		if logBody, ok := properties["log"].(string); ok {
			return c.visitEmbeddedEvent(logBody)
		}
	}
	if logBody, ok := obj["log_s"].(string); ok {
		return c.visitEmbeddedEvent(logBody)
	}
	if _, ok := obj["AuditId"]; ok {
		return c.emit(ConvertAKSAuditTableRow(obj))
	}
	c.result.SkippedRecords++
	return nil
}

// visitQueryAPITables converts the table format of the Log Analytics query REST API into rows keyed by column names.
func (c *converter) visitQueryAPITables(tables []any) error {
	for _, rawTable := range tables {
		table, ok := rawTable.(map[string]any)
		if !ok {
			c.result.SkippedRecords++
			continue
		}
		if err := c.visitQueryAPITable(table); err != nil {
			return err
		}
	}
	return nil
}

func (c *converter) visitQueryAPITable(table map[string]any) error {
	columnNames := queryAPIColumnNames(table)
	rows, _ := table["rows"].([]any)
	for _, rawRow := range rows {
		row, ok := rawRow.([]any)
		if !ok {
			c.result.SkippedRecords++
			continue
		}
		obj := map[string]any{}
		for i, cell := range row {
			if i < len(columnNames) && columnNames[i] != "" {
				obj[columnNames[i]] = cell
			}
		}
		if err := c.visitObject(obj); err != nil {
			return err
		}
	}
	return nil
}

func (c *converter) visitEmbeddedEvent(body string) error {
	decoder := json.NewDecoder(strings.NewReader(body))
	decoder.UseNumber()
	var event map[string]any
	if err := decoder.Decode(&event); err != nil || !isRawAuditEvent(event) {
		c.result.SkippedRecords++
		return nil
	}
	return c.emit(event)
}

func (c *converter) emit(event map[string]any) error {
	normalizeAuditEvent(event)
	serialized, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("failed to serialize an audit event: %w", err)
	}
	c.result.Events = append(c.result.Events, serialized)
	return nil
}

// isRawAuditEvent returns true when the object has the fields of a kube-apiserver audit event (audit.k8s.io/v1 Event).
func isRawAuditEvent(obj map[string]any) bool {
	_, hasAuditID := obj["auditID"].(string)
	_, hasStage := obj["stage"].(string)
	return hasAuditID && hasStage
}

// isAuditCategory returns false only when the object declares a diagnostic log category other than the audit categories.
func isAuditCategory(obj map[string]any) bool {
	category, _ := obj["category"].(string)
	if category == "" {
		category, _ = obj["Category"].(string)
	}
	if category == "" {
		return true
	}
	category = strings.ToLower(category)
	return category == categoryKubeAudit || category == categoryKubeAuditAdmin
}

// queryAPIColumnNames returns the column names of a table in a Log Analytics query REST API response.
func queryAPIColumnNames(table map[string]any) []string {
	columns, _ := table["columns"].([]any)
	names := make([]string, len(columns))
	for i, rawColumn := range columns {
		if column, ok := rawColumn.(map[string]any); ok {
			names[i], _ = column["name"].(string)
		}
	}
	return names
}

// readAKSAuditTableColumn returns the value of a column, or nil when the column is missing or empty.
func readAKSAuditTableColumn(row map[string]any, column string, dynamic bool) any {
	value := row[column]
	text, isString := value.(string)
	switch {
	case !isString:
		return value
	case text == "":
		return nil
	case dynamic:
		return parseDynamicString(text)
	default:
		return text
	}
}

// parseDynamicString parses a dynamic column value that a Log Analytics export serialized as a JSON string.
// It returns the original string when the string is not a JSON object or array.
func parseDynamicString(text string) any {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
		return text
	}
	decoder := json.NewDecoder(strings.NewReader(trimmed))
	decoder.UseNumber()
	var parsed any
	if err := decoder.Decode(&parsed); err != nil {
		return text
	}
	return parsed
}

// normalizeAuditEvent makes an audit event of any input format usable by the shared audit tasks.
// It fills kind and apiVersion, which the shared audit log filters require, and removes the placeholders
// that AKS writes in place of oversized objects, marking the event as truncated when the manifest source is missing.
func normalizeAuditEvent(event map[string]any) {
	if _, found := event["kind"]; !found {
		event["kind"] = "Event"
	}
	if _, found := event["apiVersion"]; !found {
		event["apiVersion"] = "audit.k8s.io/v1"
	}
	requestSkipped := removeSkippedObject(event, "requestObject")
	responseSkipped := removeSkippedObject(event, "responseObject")
	if !isManifestBodyMissing(event, requestSkipped, responseSkipped) {
		return
	}
	annotations, ok := event["annotations"].(map[string]any)
	if !ok {
		annotations = map[string]any{}
	}
	annotations[annotationTruncated] = "true"
	event["annotations"] = annotations
}

// removeSkippedObject removes the field when it holds the placeholder of an oversized object, and returns true when it did.
func removeSkippedObject(event map[string]any, field string) bool {
	if text, ok := event[field].(string); ok && text == skippedTooBigObject {
		delete(event, field)
		return true
	}
	return false
}

// isManifestBodyMissing returns true when AKS omitted the object that the shared manifest generator would read the resource from.
// The generator reads responseObject, and reads requestObject only when the response is missing or a Status.
func isManifestBodyMissing(event map[string]any, requestSkipped bool, responseSkipped bool) bool {
	if responseSkipped {
		return true
	}
	if !requestSkipped {
		return false
	}
	response, ok := event["responseObject"].(map[string]any)
	if !ok {
		return true
	}
	return response["apiVersion"] == "v1" && response["kind"] == "Status"
}
