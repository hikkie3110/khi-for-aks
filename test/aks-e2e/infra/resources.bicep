// Resources of the disposable AKS verification environment.
//
// Two Log Analytics workspaces are used on purpose:
//   - <prefix>-law-rs   : resource-specific mode -> AKSAudit / AKSAuditAdmin tables
//   - <prefix>-law-diag : Azure diagnostics mode -> AzureDiagnostics table (log_s)
// Sending the same category to the same workspace from two diagnostic settings is
// not clearly allowed by the docs, so each mode gets its own workspace. The
// storage account receives the same categories as blobs (insights-logs-*).
targetScope = 'resourceGroup'

param prefix string
param location string
param nodeVmSize string
param nodeCount int
param kubernetesVersion string
param enableKubeAudit bool
param dailyQuotaGb int
param tags object

var clusterName = '${prefix}-aks'
// 3-24 lowercase letters and digits.
var storageAccountName = take('khie2e${uniqueString(resourceGroup().id)}', 24)

var auditCategories = enableKubeAudit ? [
  'kube-audit-admin'
  'kube-audit'
] : [
  'kube-audit-admin'
]
var auditLogs = [for category in auditCategories: {
  category: category
  enabled: true
}]

resource lawResourceSpecific 'Microsoft.OperationalInsights/workspaces@2023-09-01' = {
  name: '${prefix}-law-rs'
  location: location
  tags: tags
  properties: {
    sku: {
      name: 'PerGB2018'
    }
    retentionInDays: 30
    workspaceCapping: {
      dailyQuotaGb: dailyQuotaGb
    }
  }
}

resource lawAzureDiagnostics 'Microsoft.OperationalInsights/workspaces@2023-09-01' = {
  name: '${prefix}-law-diag'
  location: location
  tags: tags
  properties: {
    sku: {
      name: 'PerGB2018'
    }
    retentionInDays: 30
    workspaceCapping: {
      dailyQuotaGb: dailyQuotaGb
    }
  }
}

resource storage 'Microsoft.Storage/storageAccounts@2023-05-01' = {
  name: storageAccountName
  location: location
  tags: tags
  sku: {
    name: 'Standard_LRS'
  }
  kind: 'StorageV2'
  properties: {
    accessTier: 'Hot'
    minimumTlsVersion: 'TLS1_2'
    allowBlobPublicAccess: false
    // collect.sh downloads blobs with the account key (--auth-mode key) so that
    // no extra role assignment is needed.
    allowSharedKeyAccess: true
    supportsHttpsTrafficOnly: true
  }
}

resource aks 'Microsoft.ContainerService/managedClusters@2024-09-01' = {
  name: clusterName
  location: location
  tags: tags
  sku: {
    name: 'Base'
    tier: 'Free'
  }
  identity: {
    type: 'SystemAssigned'
  }
  properties: {
    dnsPrefix: clusterName
    kubernetesVersion: empty(kubernetesVersion) ? null : kubernetesVersion
    enableRBAC: true
    agentPoolProfiles: [
      {
        name: 'system'
        mode: 'System'
        type: 'VirtualMachineScaleSets'
        osType: 'Linux'
        count: nodeCount
        vmSize: nodeVmSize
        osDiskSizeGB: 30
        osDiskType: 'Managed'
      }
    ]
    networkProfile: {
      networkPlugin: 'azure'
      networkPluginMode: 'overlay'
      loadBalancerSku: 'standard'
    }
  }
}

// Resource-specific mode: logAnalyticsDestinationType = Dedicated.
resource diagResourceSpecific 'Microsoft.Insights/diagnosticSettings@2021-05-01-preview' = {
  name: 'khi-e2e-resource-specific'
  scope: aks
  properties: {
    workspaceId: lawResourceSpecific.id
    logAnalyticsDestinationType: 'Dedicated'
    logs: auditLogs
  }
}

// Azure diagnostics mode (no destination type) plus the storage archive.
resource diagAzureDiagnostics 'Microsoft.Insights/diagnosticSettings@2021-05-01-preview' = {
  name: 'khi-e2e-azurediagnostics-and-storage'
  scope: aks
  properties: {
    workspaceId: lawAzureDiagnostics.id
    storageAccountId: storage.id
    logs: auditLogs
  }
}

output clusterName string = aks.name
output clusterResourceId string = aks.id
output resourceSpecificWorkspaceName string = lawResourceSpecific.name
output resourceSpecificWorkspaceId string = lawResourceSpecific.id
output resourceSpecificWorkspaceGuid string = lawResourceSpecific.properties.customerId
output azureDiagnosticsWorkspaceName string = lawAzureDiagnostics.name
output azureDiagnosticsWorkspaceId string = lawAzureDiagnostics.id
output azureDiagnosticsWorkspaceGuid string = lawAzureDiagnostics.properties.customerId
output storageAccountName string = storage.name
