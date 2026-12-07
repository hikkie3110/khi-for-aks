# AKS 監査ログファイル検査タスク

このパッケージは `Azure Kubernetes Service (AKS) Audit Log Files` 検査タイプを追加します。
AKS からエクスポートした kube-apiserver の監査ログを `audit.k8s.io/v1` のイベントに変換し、OSS Kubernetes のエクストラクタと共通の `common/k8saudit` タスクを再利用してタイムラインを作ります。

## 対応する入力形式

`ConvertAKSAuditLogFile` は JSON Lines、JSON 配列、単一の JSON ドキュメントを読み込みます。1 つのファイルに形式が混在していても構いません。

| ソース | 形 | 監査イベントの取り出し方 |
| --- | --- | --- |
| Log Analytics の `AKSAudit` / `AKSAuditAdmin` テーブル(ポータルの JSON エクスポート、`az monitor log-analytics query`) | `AuditId`、`Stage`、`ObjectRef` などの列を持つオブジェクト | 列を監査イベントのフィールドに対応付けます。JSON 文字列になった dynamic 列はパースします。 |
| Log Analytics クエリ REST API | `{"tables":[{"columns":[...],"rows":[...]}]}` | 行を列名をキーにしたオブジェクトにしてから上記と同じく扱います。 |
| `AzureDiagnostics` テーブル | `Category` と `log_s` を持つオブジェクト | `log_s` を監査イベントとしてパースします。 |
| 診断設定のアーカイブ(ストレージアカウント、Event Hub) | `{"records":[{"category":...,"properties":{"log":"..."}}]}` | `properties.log` を監査イベントとしてパースします。 |
| kube-apiserver の監査ログそのもの | `{"auditID":...,"stage":...}` | そのまま使います。 |

カテゴリが `kube-audit` / `kube-audit-admin` 以外のレコードは読み飛ばします。CSV エクスポートには対応していません。

### Azure の形式についての前提

- `AKSAudit` / `AKSAuditAdmin` の列名は [Azure Monitor のテーブルリファレンス](https://learn.microsoft.com/azure/azure-monitor/reference/tables/aksauditadmin) に従います。
- `stageTimestamp` には `StageReceivedTime` を使い、無い場合は `TimeGenerated` を使います。
- 値が `skipped-too-big-size-object` の `RequestObject` / `ResponseObject`(どの形式でも、生のイベントの `requestObject` / `responseObject` を含む)は捨てます。マニフェストの読み取り元(レスポンス、またはレスポンスが無いか `Status` のときはリクエスト)が欠けたときだけ、イベントに `audit.k8s.io/truncated` アノテーションを付けます。
- `kind` / `apiVersion` が無いイベントには `Event` / `audit.k8s.io/v1` を補います。有効な `stageTimestamp` が無いイベントは読み飛ばします。
- OSS Kubernetes の監査ログファイルと同じく、`ResponseComplete` ステージだけを使います。
- タイムライン上のクラスタ名は常に `cluster` です。1 つのファイルには 1 クラスタ分のログを入れてください。
- `kube-audit-admin` と `AKSAuditAdmin` は `get` / `list` を含まないため、期間中に読み取りしかされなかったリソースは表示されないことがあります。

タスクグラフは [README.md](./README.md) を参照してください。
