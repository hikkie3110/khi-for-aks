// Disposable AKS environment for verifying KHI's AKS support on a real cluster.
// Deploy at subscription scope: it creates its own resource group so that
// teardown is a single `az group delete`.
targetScope = 'subscription'

@description('Prefix used for the resource group and resource names. Lowercase letters, digits and hyphens.')
@minLength(3)
@maxLength(20)
param prefix string = 'khi-e2e'

@description('Azure region. The storage account must be in the same region as the cluster, so everything goes here.')
param location string = 'japaneast'

@description('VM size of the single system node. System pools need 4+ vCPUs and 4+ GB and cannot use B-series. Change it if the size is not offered in the region or your quota.')
param nodeVmSize string = 'Standard_D4s_v5'

@description('Node count of the system pool. 1 is enough for the sample workload.')
@minValue(1)
@maxValue(3)
param nodeCount int = 1

@description('Kubernetes version. Empty means the region default.')
param kubernetesVersion string = ''

@description('Also send the full kube-audit category (includes get/list, much larger). Needed to verify the AKSAudit and AzureDiagnostics:kube-audit tables.')
param enableKubeAudit bool = true

@description('Daily ingestion cap per Log Analytics workspace in GB, as a cost guard. -1 means no cap.')
param dailyQuotaGb int = 2

@description('Free-form value stored in the expiresAt tag, as a reminder to delete the environment.')
param expiresAt string = ''

var resourceGroupName = '${prefix}-rg'
var tags = {
  purpose: 'khi-aks-e2e'
  disposable: 'true'
  expiresAt: expiresAt
}

resource rg 'Microsoft.Resources/resourceGroups@2024-03-01' = {
  name: resourceGroupName
  location: location
  tags: tags
}

module env 'resources.bicep' = {
  name: '${prefix}-resources'
  scope: rg
  params: {
    prefix: prefix
    location: location
    nodeVmSize: nodeVmSize
    nodeCount: nodeCount
    kubernetesVersion: kubernetesVersion
    enableKubeAudit: enableKubeAudit
    dailyQuotaGb: dailyQuotaGb
    tags: tags
  }
}

output resourceGroupName string = rg.name
output clusterName string = env.outputs.clusterName
output clusterResourceId string = env.outputs.clusterResourceId
output resourceSpecificWorkspaceName string = env.outputs.resourceSpecificWorkspaceName
output resourceSpecificWorkspaceId string = env.outputs.resourceSpecificWorkspaceId
output resourceSpecificWorkspaceGuid string = env.outputs.resourceSpecificWorkspaceGuid
output azureDiagnosticsWorkspaceName string = env.outputs.azureDiagnosticsWorkspaceName
output azureDiagnosticsWorkspaceId string = env.outputs.azureDiagnosticsWorkspaceId
output azureDiagnosticsWorkspaceGuid string = env.outputs.azureDiagnosticsWorkspaceGuid
output storageAccountName string = env.outputs.storageAccountName
