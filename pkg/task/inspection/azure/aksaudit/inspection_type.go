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
	"math"

	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// InspectionTypeID is the ID of the inspection type reading AKS audit log export files.
const InspectionTypeID = "azure-aks-audit-from-files"

// AKSAuditLogFilesInspectionType reads kube-apiserver audit logs exported from Azure Kubernetes Service (AKS).
var AKSAuditLogFilesInspectionType = coreinspection.InspectionType{
	Id:          InspectionTypeID,
	Name:        "Azure Kubernetes Service (AKS) Audit Log Files",
	Description: "Parse kube-audit / kube-audit-admin logs exported from AKS (Log Analytics AKSAudit / AKSAuditAdmin tables, AzureDiagnostics, or diagnostic setting archives) to visualize cluster operations on timelines.",
	Icon:        "assets/icons/k8s.png",
	Priority:    math.MaxInt - 1100,
	Labels: map[string]string{
		inspectioncore.InspectionTypeLabelKeyLogSource:    "file",
		inspectioncore.InspectionTypeLabelKeyEnvironment:  "azure",
		inspectioncore.InspectionTypeLabelKeyBasePlatform: "kubernetes",
	},
}
