<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./docs/images/logo-dark.svg">
    <img alt="Kubernetes History Inspector" src="./docs/images/logo-light.svg" width="50%">
  </picture>
</p>
<table align="center">
  <tr>
    <td align="center">
      Language: <a href="./README.md">English</a> | 日本語
    </td>
  </tr>
  <tr>
    <td align="center">
      <a href="https://opensource.org/licenses/Apache-2.0"><img src="https://img.shields.io/badge/License-Apache_2.0-blue.svg" alt="License"></a>
    </td>
  </tr>
</table>

<hr/>

# Kubernetes History Inspector for AKS

このリポジトリは [Kubernetes History Inspector (KHI)](https://github.com/GoogleCloudPlatform/khi) を **Azure Kubernetes Service (AKS)** で使えるようにしたフォークです。
AKS の kube-apiserver 監査ログ（`kube-audit` / `kube-audit-admin`）を Azure Log Analytics から直接読み込むか、エクスポートしたファイルをアップロードして、クラスタ内のリソースの変更をタイムラインとトポロジーで可視化します。
クラスタにエージェントを入れる必要はありません。

> [!WARNING]
> **実際の AKS クラスタではまだ動作確認していません。** Azure 側の列名やクエリの挙動は Azure Monitor のドキュメントをもとに実装しており、ユニットテストのみ通っています。
> 実クラスタでの確認手順は [test/aks-e2e](/test/aks-e2e/README.md) にあります。うまく動かない場合は [Issue](https://github.com/hikkie3110/khi-for-aks/issues) で教えてください。

<table width="100%">
  <thead>
    <tr>
      <th width="50%" align="center">タイムラインビュー</th>
      <th width="50%" align="center">トポロジービュー</th>
    </tr>
  </thead>
  <tbody>
    <tr>
      <td valign="top" align="center">
        <img alt="Timeline view" src="./docs/images/timeline.png" width="100%">
        <p align="left">監査ログから特定期間の複数リソースに対する変更、ステータス等の遷移をタイムラインと差分で表示。</p>
      </td>
      <td valign="top" align="center">
        <img alt="Topology view" src="./docs/images/topology-view.png" width="100%">
        <p align="left">kube-apiserver の監査ログから復元した特定タイミングのリソースの関係性を可視化。</p>
      </td>
    </tr>
  </tbody>
</table>

## AKS で使えるインスペクションタイプ

| インスペクションタイプ（画面上の名前） | ログの読み込み元 | Azure の認証 | 向いている場面 |
| --- | --- | --- | --- |
| **Azure Kubernetes Service (Log Analytics)** | Log Analytics ワークスペースに KHI から直接クエリ | 必要 | 普段の調査。期間とクラスタ名を指定するだけ |
| **Azure Kubernetes Service (AKS) Audit Log Files** | エクスポートした監査ログファイル（JSON / JSONL）をアップロード | 不要（エクスポートする側だけ必要） | KHI を動かすマシンから Azure に接続できない、ログを他の人から受け取った、ストレージアカウントにアーカイブしている |
| OSS Kubernetes Log Files | 整形済みの kube-apiserver 監査ログ JSONL をアップロード | 不要 | 上の 2 つが合わないときの予備の手段（[手順](/docs/ja/setup-guide/aks-audit-logs.md)） |

現時点で読み込めるのは **kube-apiserver の監査ログだけ**です。コンテナログ（`ContainerLogV2`）、ノードのログ、`KubeEvents` テーブルの Kubernetes イベントはまだ読みません。

## 前提条件

### Azure 側

- **Azure CLI**（`az`）がインストールされていて `az login` 済みであること
- AKS クラスタの **診断設定** で `kube-audit-admin`（または `kube-audit`）を Log Analytics ワークスペースに送っていること（設定方法は下の「1. 診断設定」）
- 監査ログのテーブルが **Analytics プラン** であること（既定のまま）。Basic / Auxiliary プランのテーブルは読めません。
- 次の Azure RBAC ロール

| 作業 | 必要なロール | スコープ |
| --- | --- | --- |
| 診断設定を作る（最初の 1 回だけ） | `Monitoring Contributor`（または `Microsoft.Insights/diagnosticSettings/write` を含むロール） | AKS クラスタ |
| KHI から Log Analytics を読む / ログをエクスポートする | `Log Analytics Reader`（または `Microsoft.OperationalInsights/workspaces/query/read` を含むロール） | Log Analytics ワークスペース |

### KHI を動かすマシン

- 最新の Google Chrome（KHI は Chrome でのみテストされています）
- このフォークにはビルド済みのコンテナイメージがないため、ソースからビルドします。必要なもの: `git`、`make`、Go 1.27.3 以上、Node.js 26（[`.node-version`](/.node-version)）
- コンテナで動かす場合は `docker`

## 1. 診断設定で監査ログを Log Analytics に送る

```bash
RG=<AKSクラスタのリソースグループ>          # MC_ で始まるノードリソースグループではない
AKS=<AKSクラスタ名>
WS_RG=<ワークスペースのリソースグループ>
WS=<Log Analytics ワークスペース名>

AKS_ID=$(az aks show -g "$RG" -n "$AKS" --query id -o tsv)
WS_ID=$(az monitor log-analytics workspace show -g "$WS_RG" -n "$WS" --query id -o tsv)

az monitor diagnostic-settings create \
  --name khi-audit \
  --resource "$AKS_ID" \
  --workspace "$WS_ID" \
  --export-to-resource-specific true \
  --logs '[{"category":"kube-audit-admin","enabled":true}]'
```

- `--export-to-resource-specific true` を付けると `AKSAuditAdmin` テーブル（おすすめ）に、付けないと `AzureDiagnostics` テーブルに入ります。どちらも KHI で読めます。
- `kube-audit-admin` は `get` / `list` を含まないぶん安く、KHI のタイムライン作成にはこれで十分です。
- ログは **診断設定を有効にした後の分だけ** 送られ、届くまで数分かかることがあります。
- ポータルでは、AKS クラスタ →「監視」→「診断設定」→「診断設定を追加する」→ `Kubernetes Audit Admin Logs` にチェック →「Log Analytics ワークスペースへの送信」→ 送信先テーブル「リソース固有」で保存します。

KHI のフォームに入れる **ワークスペース ID（GUID）** は次で確認できます。リソース ID ではありません。

```bash
az monitor log-analytics workspace show -g "$WS_RG" -n "$WS" --query customerId -o tsv
```

## 2. KHI をビルドして起動する

### ローカルで実行する（おすすめ）

KHI は Azure SDK の `DefaultAzureCredential` で認証するので、`az login` 済みのマシンでそのまま Log Analytics を読めます。

```bash
git clone https://github.com/hikkie3110/khi-for-aks.git
cd khi-for-aks
(cd web && npm install)   # フロントエンドの npm パッケージをインストール
make build                # コード生成とビルドを行い ./khi を作る

az login
./khi
```

ブラウザで `http://localhost:8080` を開きます。

### コンテナで実行する

<details>

コンテナには Azure CLI が入っていないため、`az login` の認証情報は使えません。サービスプリンシパルの環境変数（`DefaultAzureCredential` の `EnvironmentCredential`）を渡します。ファイルアップロードだけを使う場合は環境変数は不要です。

```bash
(cd web && npm install)
make build                          # コード生成とフロントエンドのビルド結果がイメージに含まれる
docker build -t khi-for-aks .

docker run --rm -p 127.0.0.1:8080:8080 \
  -e AZURE_TENANT_ID -e AZURE_CLIENT_ID -e AZURE_CLIENT_SECRET \
  khi-for-aks
```

サービスプリンシパルにはワークスペースの `Log Analytics Reader` を付けておいてください。Azure 上の VM などで動かす場合は、マネージド ID でも認証できます。

</details>

## 3. 使い方

どのタイプも「New Inspection」→ インスペクションタイプを選ぶ → フォームを入力 →「Run」→ 終わったら「Open」でタイムラインを開く、という流れです。画面の操作は [ユーザーガイド](/docs/ja/guide/00-introduction.md) を参照してください。

### Azure Kubernetes Service (Log Analytics)

Log Analytics ワークスペースに直接クエリします。

| 項目 | 入力するもの |
| --- | --- |
| Log Analytics workspace ID | ワークスペース ID（GUID）。ポータルのワークスペース概要の「ワークスペース ID」 |
| Cluster name | AKS クラスタ名。`_ResourceId` の末尾と照合します |
| Audit log table | `AKSAuditAdmin`（既定）、`AKSAudit`、`AzureDiagnostics:kube-audit-admin`、`AzureDiagnostics:kube-audit` から、診断設定に合わせて選ぶ |
| End time / Duration | 調べたい期間 |

- 取得するのは `ResponseComplete` ステージで、`get` / `list` / `watch` 以外の操作だけです。
- 期間は 10 分ごとに分けて問い合わせ、Log Analytics の上限（約 50 万行 / 64 MB）に当たった区間はさらに細かく分けて取り直します。
- 同じワークスペースに別のリソースグループから同名のクラスタがログを送っていると、両方のログが混ざります。
- 使うのは Azure パブリッククラウドのエンドポイントだけです（Azure Government / China は未対応）。

### Azure Kubernetes Service (AKS) Audit Log Files

エクスポートした監査ログファイルを「AKS Audit Log File」にアップロードします。次の形式をそのまま読めます（JSON 配列、JSON Lines のどちらでも可）。

- `AKSAudit` / `AKSAuditAdmin` テーブルのクエリ結果（ポータルの JSON エクスポート、`az monitor log-analytics query` の出力、Log Analytics クエリ REST API のレスポンス）
- `AzureDiagnostics` テーブルの行（`log_s` 列を監査イベントとして読む）
- 診断設定でストレージアカウント / Event Hub に送ったアーカイブ（`{"records":[...]}` 形式）
- kube-apiserver の生の監査ログ

例: `AKSAuditAdmin` から期間を指定してエクスポートする

```bash
WS_GUID=$(az monitor log-analytics workspace show -g "$WS_RG" -n "$WS" --query customerId -o tsv)

az monitor log-analytics query \
  --workspace "$WS_GUID" \
  --analytics-query "AKSAuditAdmin
    | where TimeGenerated between (datetime(2026-12-07T00:00:00Z) .. datetime(2026-12-07T06:00:00Z))
    | where _ResourceId endswith '/managedclusters/$AKS'
    | where Verb !in ('get', 'list', 'watch')" \
  -o json > aks_audit.json
```

- タイムライン上のクラスタ名は常に `cluster` になります。1 つのファイルには 1 クラスタ分のログだけを入れてください。
- 1 回のクエリで返るのは約 50 万行 / 64 MB までで、それを超えると途中で切れます。ログが多いクラスタでは期間を分けて複数のファイルに出力してください。
- CSV エクスポートには対応していません。
- 監査ログにはリクエスト・レスポンスの本文が含まれます。ファイルの取り扱いに注意してください。

### OSS Kubernetes Log Files（予備の手段）

上の 2 つで読めない場合は、監査ログを kube-apiserver と同じ形の JSONL に整形して、上流 KHI 由来の「OSS Kubernetes Log Files」で読み込めます。手順は [AKS の監査ログを KHI で可視化する](/docs/ja/setup-guide/aks-audit-logs.md) を参照してください。

## うまくいかないとき

| 症状 | 確認すること |
| --- | --- |
| Log Analytics タイプで認証エラーになる | `az login` 済みか、`az account show` のテナントが正しいか。コンテナなら `AZURE_*` 環境変数を渡しているか |
| 権限エラー（403）になる | 実行している ID がワークスペースに `Log Analytics Reader` を持っているか |
| テーブルが見つからない | 診断設定の送信先モードと「Audit log table」の選択が合っているか（リソース固有 → `AKSAuditAdmin`、Azure 診断 → `AzureDiagnostics:...`） |
| 実行は成功するがタイムラインが空 | 期間内に診断設定が有効だったか、クラスタ名が正しいか。ポータルのログ画面で `AKSAuditAdmin \| take 10` が返るか |
| Pod のログやノードのログが見えない | 現時点では監査ログのみが対象です |

## 上流の KHI と Google Cloud 向け機能について

このフォークは [GoogleCloudPlatform/khi](https://github.com/GoogleCloudPlatform/khi) をもとにしています。上流の Google Cloud 向け機能（GKE、Cloud Composer、Cloud Logging など）のコードはそのまま残っていますが、このフォークでは動作確認も説明もしていません。Google Cloud で使う場合は上流のリポジトリと公式イメージ `gcr.io/kubernetes-history-inspector/release` を使ってください。

その他のドキュメント（上流から引き継いだもの）:

- [ユーザーガイド](/docs/ja/guide/00-introduction.md)
- [Job モードガイド](/docs/ja/setup-guide/job-mode.md)（Web サーバを起動せずに `.khi` ファイルを作る）
- [開発ガイド](/docs/ja/development-contribution/development-guide.md)

## 免責事項

このフォークは Microsoft、Google いずれの公式製品でもありません。不具合や要望は [このリポジトリの Issue](https://github.com/hikkie3110/khi-for-aks/issues) にお寄せください。

> [!IMPORTANT]
> KHI のポートをインターネットに公開しないでください。
> KHI 自身は認証・認可の機能を持たず、ローカルユーザーからのアクセスだけを想定しています。
