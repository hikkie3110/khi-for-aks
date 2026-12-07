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

package aksaudit_impl

import (
	"fmt"
	"io"

	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/formtask"
	"github.com/GoogleCloudPlatform/khi/pkg/server/upload"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/azure/aksaudit"
)

var _ upload.UploadFileVerifier = (*aksAuditLogFileVerifier)(nil)

var inputAuditLogFilesTask = formtask.DefineFileForm(
	aksaudit.InputAuditLogFilesFormTaskID,
	1000,
	"AKS Audit Log File",
	"Upload kube-audit or kube-audit-admin logs exported from AKS in JSON or JSON Lines: rows of the AKSAudit / AKSAuditAdmin or AzureDiagnostics table in Log Analytics, or the diagnostic setting archive in a storage account.",
	&aksAuditLogFileVerifier{},
)

// aksAuditLogFileVerifier verifies that an uploaded file is JSON data holding at least one kube-apiserver audit event.
type aksAuditLogFileVerifier struct{}

// Verify implements upload.UploadFileVerifier.
func (v *aksAuditLogFileVerifier) Verify(storeProvider upload.UploadFileStoreProvider, token upload.UploadToken) error {
	reader, err := storeProvider.Read(token)
	if err != nil {
		return fmt.Errorf("failed to read the uploaded file")
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		return fmt.Errorf("failed to read the uploaded file: %w", err)
	}
	result, err := aksaudit.ConvertAKSAuditLogFile(data)
	if err != nil {
		return err
	}
	if len(result.Events) == 0 {
		return fmt.Errorf("no kube-apiserver audit event was found in the uploaded file (%d records were not audit events)", result.SkippedRecords)
	}
	return nil
}
