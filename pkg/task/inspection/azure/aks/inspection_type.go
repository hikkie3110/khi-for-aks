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
	"math"

	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// InspectionTypeID is the ID of the AKS inspection type.
const InspectionTypeID = "azure-aks-log-analytics"

// AKSLogAnalyticsInspectionType queries AKS control plane logs stored in an Azure Log Analytics workspace.
var AKSLogAnalyticsInspectionType = coreinspection.InspectionType{
	Id:          InspectionTypeID,
	Name:        "Azure Kubernetes Service (Log Analytics)",
	Description: "Query kube-apiserver audit logs of an AKS cluster from an Azure Log Analytics workspace to visualize cluster operations on timelines.",
	Icon:        "assets/icons/k8s.png",
	Priority:    math.MaxInt - 2000,
	Labels: map[string]string{
		inspectioncore.InspectionTypeLabelKeyLogSource:    "azure_log_analytics",
		inspectioncore.InspectionTypeLabelKeyEnvironment:  "azure",
		inspectioncore.InspectionTypeLabelKeyBasePlatform: "kubernetes",
	},
}
