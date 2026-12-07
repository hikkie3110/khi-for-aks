# azure/aks

インスペクションタイプ `azure-aks-log-analytics` は、Azure Kubernetes Service (AKS) クラスタの kube-apiserver 監査ログを
Azure Log Analytics ワークスペースから直接取得し、共通の `common/k8saudit` パーサーに渡します。

## 前提条件

- AKS クラスタの診断設定で `kube-audit` または `kube-audit-admin` を Log Analytics ワークスペースに送信していること。
- KHI を実行するマシンが `DefaultAzureCredential`（環境変数、ワークロード ID、マネージド ID、`az login`）で Azure のトークンを取得できること。
- 監査ログのテーブルが Analytics テーブルプランであること。Basic / Auxiliary プランは `/search` API にしか対応しておらず、このモジュールはまだそれを呼び出しません。
- その ID がワークスペースに対して `Log Analytics Reader`（または `Microsoft.OperationalInsights/workspaces/query/read` を含むロール）を持つこと。

## フォーム

| 項目 | 説明 |
| --- | --- |
| Log Analytics workspace ID | ワークスペースの GUID（ARM リソース ID ではありません）。 |
| Cluster name | `_ResourceId` の末尾と照合します。 |
| Audit log table | `AKSAuditAdmin`（既定）、`AKSAudit`、`AzureDiagnostics:kube-audit-admin`、`AzureDiagnostics:kube-audit`。 |
| End time / Duration | `TimeGenerated` に対するクエリ時間範囲。 |

## タスク

タスクグラフは README.md を参照してください。

- `audit-log-query` は、リソース固有テーブルでは AKSAudit の列を、`AzureDiagnostics` では `Category` と `log_s` を返す KQL を組み立てます（`kql.go`）。
  結果は AKS ファイル取り込みと共通の `azure/aksaudit.ConvertAKSAuditLogFile` で `audit.k8s.io/v1` Event に変換します。
  取得するのは `ResponseComplete` かつ読み取り以外の verb のイベントのみです。
- 時間範囲は 10 分単位で問い合わせます。部分結果（50 万行 / 64 MB の上限超過など）が返った場合は 30 秒まで半分に分割して再取得します。
- 組み直したログは生の監査ログと同じ JSON 形なので、フィールド抽出には `oss/k8s` の抽出関数を再利用しています。

## 既知の制限

- 対応しているのは監査ログのみです。コンテナログ（`ContainerLogV2`）、ノードログ、`KubeEvents` の Kubernetes イベントはまだ読みません。
- Azure パブリッククラウドのエンドポイントのみ使用します。
- 同じワークスペースに同名のクラスタが別リソースグループから送信している場合は混在します。
