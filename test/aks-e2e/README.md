# AKS 実クラスタ検証キット（使い捨て）

KHI の AKS 対応（PR #1〜#3）を実際の AKS クラスタで確かめるための、使い捨て環境一式です。
作って、監査ログを出して、確認して、消すまでをスクリプトで行います。

確認する項目と手順は [CHECKLIST.md](./CHECKLIST.md) にまとめています。

## 何が作られるか

IaC は **Bicep** を選びました（Terraform ではありません）。Azure だけで完結し、state ファイルを管理しなくてよく、
後片付けがリソースグループの削除 1 回で済むためです。

| リソース | 名前（既定） | 用途 |
| --- | --- | --- |
| リソースグループ | `khi-e2e-rg` | すべてをこの中に作る |
| AKS | `khi-e2e-aks` | Free ティア、ノード 1 台（`Standard_D4s_v5`）、Azure CNI Overlay |
| Log Analytics ワークスペース | `khi-e2e-law-rs` | 診断設定「リソース固有」モード → `AKSAudit` / `AKSAuditAdmin` テーブル |
| Log Analytics ワークスペース | `khi-e2e-law-diag` | 診断設定「Azure 診断」モード → `AzureDiagnostics` テーブル（`log_s`） |
| ストレージアカウント | `khie2e<ランダム>` | 同じログの BLOB アーカイブ（`insights-logs-kube-audit(-admin)`） |
| 診断設定 ×2 | `khi-e2e-resource-specific` / `khi-e2e-azurediagnostics-and-storage` | `kube-audit-admin` と `kube-audit` を上記に送る |

ワークスペースを 2 つに分けているのは、同じカテゴリを同じワークスペースに 2 つのモードで送れるかがドキュメントで明確でないためです。
これで 3 つの PR が読むすべての形式（リソース固有テーブル、`AzureDiagnostics`、ストレージ BLOB）が一度にそろいます。

## 費用の目安

【概算・未検証】東日本リージョン、数時間の利用を想定しています。正確な金額は [Azure 料金計算ツール](https://azure.microsoft.com/pricing/calculator/) で確認してください。

- AKS コントロールプレーン: Free ティアなので無料
- ノード VM（`Standard_D4s_v5` ×1）+ OS ディスク 30GB + Standard Load Balancer / パブリック IP: 1 時間あたり数十円程度。
  システムノードプールは 4 vCPU 以上が必要で、B シリーズは使えないため、これが最小クラスです（[Microsoft Learn](https://learn.microsoft.com/azure/aks/use-system-pools)）
- Log Analytics: 取り込み量に比例（GB 単価は数百円）。`kube-audit`（get/list を含む全量）は量が多いので、
  **各ワークスペースに 1 日 2GB の取り込み上限**をかけています（`DAILY_QUOTA_GB` で変更可）
- ストレージ: ごくわずか

実際の取り込み量は `scripts/collect.sh check` の `usage-rs` / `usage-diag` で確認できます（チェック項目 C-4）。
**使い終わったら必ず `scripts/down.sh` を実行してください。**

`kube-audit`（全量）が不要なら `ENABLE_KUBE_AUDIT=false` で作るとログ量が大きく減ります。ただしその場合 `AKSAudit` と `AzureDiagnostics:kube-audit` は確認できません。

## 必要なもの

- Azure サブスクリプション（リソースグループを作れる権限。Owner または Contributor）
- Azure CLI（`az`、2.60 以降を推奨）で `az login` 済み。Bicep は `az` が自動で取得します
- `kubectl`、`jq`
- bash（macOS / Linux / WSL）
- Go（`go.mod` のバージョン。自動判定と KHI のビルドに使う）、`git`
- 手で KHI の画面を見る場合のみ Docker や Node.js（CHECKLIST.md の手順 6）

## 自動で全部流す（おすすめ）

チェックリストの項目は自動テストになっています。次の 1 コマンドで、作成からワークロード、ログの到着待ち、確認クエリ、
KHI（PR #2/#3 を取り込んでビルド）での読み込みと結果の検査、後片付けまでを行い、項目ごとに PASS / FAIL を出します。

```bash
cd test/aks-e2e
az login
scripts/verify.sh --up --down     # 全体で 40〜60 分ほど
```

- 結果は `out/report.md`（項目 ID・結果・観測値の表）と `out/go-test.log` に残ります。1 つでも FAIL があれば終了コードは 1 です
- `--down` を付けると、テストが失敗しても最後に環境を削除します。調べ直したいときは外して、あとで `scripts/down.sh`
- 2 回目以降は `scripts/verify.sh --skip-workload --no-wait` で、同じログに対して確認だけをやり直せます
- KHI は `out/khi-src` に `origin/main` + PR #2 + PR #3 をマージした作業ツリーを作ってビルドします（Go が必要、npm は不要）。
  自分でビルドした KHI を使うときは `KHI_BIN=/path/to/khi` を指定します
- 自動判定の中身は `verify/*_test.go`（`go test -tags aks_e2e`）です。タグなしの通常の `go test ./...` には含まれません

## 手で 1 段ずつ動かす

```bash
cd test/aks-e2e

# 1. 環境を作る（10 分前後）。リージョンや VM サイズは環境変数で変更可
LOCATION=japaneast NODE_VM_SIZE=Standard_D4s_v5 scripts/up.sh

# 2. サンプルワークロードを流す（15 分前後）。各フェーズの時刻は out/workload-timeline.tsv に残る
scripts/workload.sh

# 3. ログが届くのを 10〜15 分待ってから、確認クエリを実行
scripts/collect.sh check

# 4. KHI に読ませるファイルを書き出す（out/export/）
scripts/collect.sh export

# 5. 自動判定だけを実行する（KHI のビルドも含む）。手で確かめるなら CHECKLIST.md の手順 6
scripts/verify.sh --skip-workload --no-wait

# 6. 後片付け
scripts/down.sh
```

`up.sh` は kubeconfig を `out/kubeconfig` に書き出すので、普段使っている `~/.kube/config` は変更しません。
手で `kubectl` を使うときは `source out/env.sh && export KUBECONFIG=$PWD/out/kubeconfig` してください。

### up.sh の環境変数

| 変数 | 既定値 | 説明 |
| --- | --- | --- |
| `PREFIX` | `khi-e2e` | リソース名の接頭辞。複数環境を並べるときに変える |
| `LOCATION` | `japaneast` | リージョン |
| `NODE_VM_SIZE` | `Standard_D4s_v5` | システムプールなので 4 vCPU 以上・B シリーズ以外。使えない場合は `Standard_D4as_v5`、`Standard_D4ds_v5` など |
| `NODE_COUNT` | `1` | ノード数 |
| `K8S_VERSION` | （空＝既定） | Kubernetes バージョン |
| `ENABLE_KUBE_AUDIT` | `true` | `kube-audit`（全量）も送るか |
| `DAILY_QUOTA_GB` | `2` | ワークスペースごとの 1 日の取り込み上限（GB）。`-1` で無制限 |
| `AZURE_SUBSCRIPTION_ID` | 現在の `az account` | 使うサブスクリプション |

### workload.sh が起こすこと

| フェーズ | 内容 | 監査ログで見たいもの |
| --- | --- | --- |
| setup | Namespace、ServiceAccount、Role、RoleBinding | RBAC リソースの create |
| deploy | ConfigMap + Deployment(3) + Service | Deployment / ReplicaSet / Pod の生成 |
| scale | 3 → 5 → 2 | `deployments/scale`、Pod の増減 |
| config-change | ConfigMap 更新、`rollout restart` | ConfigMap の差分、新しい ReplicaSet |
| image-rollout | イメージ v1 → v2、`rollout undo` | リビジョンの切り替わり |
| patch-styles | label / annotate / server-side apply | patch の種類の違い |
| custom-resource | CRD と Widget の作成・変更・削除 | カスタムリソース |
| job | Job の完了 | Job / Pod の完了 |
| secret | Secret の作成・置き換え | 監査レベル（Metadata のみか） |
| large-objects | 約 16KB / 48KB / 200KB / 690KB の ConfigMap | `skipped-too-big-size-object`、`log_s` の切り捨て |
| failures | ImagePullBackOff、CrashLoopBackOff、422、403（なりすまし）、409、404 | エラー応答、`ImpersonatedUser` |
| node-and-exec | ノードの cordon / uncordon、`kubectl exec` | Node の変更、`pods/exec` サブリソース |
| cleanup | すべて削除（`--keep` で省略） | delete、Namespace の終了処理 |

フェーズの間には 30 秒（`PAUSE`）の間隔を空けて、タイムライン上で区別しやすくしています。

## ファイル構成

```
test/aks-e2e/
├── README.md          この説明
├── CHECKLIST.md       確認項目と手順（PR ごとの前提と対応）
├── infra/
│   ├── main.bicep     サブスクリプションスコープ。リソースグループを作ってモジュールを呼ぶ
│   └── resources.bicep AKS、ワークスペース 2 つ、ストレージ、診断設定 2 つ
├── manifests/         サンプルアプリと、わざと失敗させるワークロード
├── kql/               確認用の KQL（{FROM} などのプレースホルダは collect.sh が埋める）
├── scripts/
│   ├── up.sh          作成
│   ├── workload.sh    監査イベントを起こす
│   ├── collect.sh     確認クエリと書き出し
│   ├── verify.sh      全自動実行（待機、KHI ビルド、自動判定）
│   └── down.sh        削除
├── verify/            自動判定（Go テスト。ビルドタグ aks_e2e）
└── out/               生成物（git 管理外）。監査ログには機密情報が含まれ得るので共有しないこと
```

## 注意

- このキットは実際の Azure 環境ではまだ実行していません。自動判定と KHI の部分は、手元で作った模擬データでは動作を確認しています。
- 監査ログにはリクエスト・レスポンス本文が含まれます。`out/` の中身はそのまま共有しないでください。
- `down.sh` はワークスペースを `--force` で完全に削除します。ソフト削除のまま同じ名前で作り直すと、前回のログが復活して検証結果が混ざるためです。
