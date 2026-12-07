# AKS 実クラスタ検証チェックリスト

PR #1〜#3 は、Azure のドキュメントと推測をもとに書かれていて、実際の AKS ではまだ試していません。
このチェックリストは、それぞれの前提を実クラスタで確かめるための項目と手順です。
環境の作り方は [README.md](./README.md) を参照してください。

| PR | 内容 | ブランチ |
| --- | --- | --- |
| #1 | 既存の OSS アップロードモードで AKS の監査ログを読む手順書（`docs/ja/setup-guide/aks-audit-logs.md`） | `claude/project-thread-0xx1d2` |
| #2 | Log Analytics に直接クエリする `azure/aks` モジュール（`Azure Kubernetes Service (Log Analytics)`） | `claude/project-thread-1obf3n` |
| #3 | AKS からエクスポートしたファイルを読む `azure/aksaudit` モジュール（`Azure Kubernetes Service (AKS) Audit Log Files`） | `claude/project-thread-n2abbh` |

各項目の「どこで見るか」は、`scripts/collect.sh check` が `out/checks/` に書き出すファイル名です。

## 自動実行

ほとんどの項目は自動テストになっています。`scripts/verify.sh --up --down` で全部流れ、`out/report.md` に項目ごとの結果が出ます
（詳しくは [README.md](./README.md)）。この下の手順は、自動判定の中身の説明と、手で確かめ直すときの手順を兼ねています。

| 種類 | 項目 | 判定方法 |
| --- | --- | --- |
| 自動判定 | C-1, C-2, C-5〜C-10, 1-1, 1-3〜1-6, 2-1〜2-7, 3-1〜3-4, 3-6, 3-7 | 期待と違えば FAIL |
| 観測のみ | C-3, C-4, C-11, C-12, 1-2, 3-8 | 値を report.md に記録（極端な場合だけ FAIL） |
| 手動 | 2-8（任意）, 3-5 | SKIP と表示。手順は下を参照 |

KHI を使う項目（1-5, 2-4〜2-7, 3-1〜3-7）は、KHI をジョブモード（`--job-mode`）で動かして `.khi` ファイルを作り、
KHI サーバーと同じ読み込み処理でタイムラインを取り出して、次を確かめます。

- `khi-e2e` 名前空間の主なリソース（`deployment/web` など 11 個）がそろっている
- `deployment/web` のリビジョンが 6 個以上、削除したリソースが「削除済み」で終わっている（cleanup を実行した場合）
- 403 になった `configmap/forbidden-cm` に ERROR のログがある
- 名前が `unknown` のリソースや、名前空間付きのはずが `cluster-scope` に入ったリソースがない
- 形式やモードを変えても、同じリソースが同じリビジョン数で出る（1-6, 2-7, 3-7）

> [!NOTE]
> 模擬データで試したところ、`RequestObject` / `ResponseObject` に `skipped-too-big-size-object` という文字列が入った行があると、
> OSS アップロードモード（PR #1 のルート A）は KHI の処理全体が `failed to intern resource body for revision` で失敗しました。
> 実際の AKS でこの値が出るかどうかを 1-5 と C-11 で確かめます。生の監査 JSON（`log_s`、BLOB）にも同じ文字列が入る場合は、
> PR #3 の `AzureDiagnostics` と BLOB の読み込み（3-3, 3-4）も同じ理由で失敗します。

---

## 手順

### 手順 1. 環境を作る

```bash
cd test/aks-e2e
scripts/up.sh
```

- [ ] **C-1** 診断設定が 2 つでき、想定どおりになっている
  - 見るもの: `up.sh` の最後に出る一覧（`out/diagnostic-settings.json`）
  - 期待: `khi-e2e-resource-specific` は `destinationType: Dedicated` で `law-rs` 宛て、
    `khi-e2e-azurediagnostics-and-storage` は `destinationType` が空（null）で `law-diag` とストレージ宛て。
    どちらも `kube-audit-admin`（と `kube-audit`）
  - もしデプロイが「同じカテゴリを複数の設定で送れない」などのエラーで失敗したら、それ自体が重要な結果です。エラー文を記録してください

### 手順 2. ワークロードを流す

```bash
scripts/workload.sh          # 終わると out/workload-timeline.tsv と out/workload-window.sh ができる
```

- 途中で失敗したフェーズがあればメモしておきます（イメージの取得制限などで失敗した場合は `WEB_IMAGE_V1` などを変えて再実行）
- 「failed as expected」と出るのは正常です（わざと失敗させています）

### 手順 3. ログが届くのを待つ

10〜15 分待ちます。届いたかどうかは、ポータルでワークスペースを開き「ログ」で次を実行して確認できます。

```kusto
AKSAuditAdmin | where TimeGenerated > ago(1h) | count
```

- [ ] **C-2** テーブルとコンテナができている
  - `law-rs` に `AKSAuditAdmin`（と `AKSAudit`）、`law-diag` に `AzureDiagnostics`、
    ストレージに `insights-logs-kube-audit-admin`（と `insights-logs-kube-audit`）コンテナ
- [ ] **C-3** 取り込みの遅れ
  - 見るもの: `stage-time-AKSAuditAdmin.json` の `avgIngestLagSec` / `maxIngestLagSec`
  - 意味: 操作してから何秒後にクエリできるか。PR #2 で「直近の時間範囲」を指定したときに取りこぼすかどうかに関わる

### 手順 4. 確認クエリを実行する

```bash
scripts/collect.sh check
```

結果は画面に表で出て、`out/checks/*.json` にも保存されます。以下の項目を埋めます。

#### 共通（3 つの PR すべてに関係）

- [ ] **C-4** ログ量と費用
  - 見るもの: `usage-rs.json` / `usage-diag.json`（MB）
  - 記録: `AKSAudit` / `AKSAuditAdmin` / `AzureDiagnostics` それぞれの MB と、環境を作ってからの経過時間。
    `kube-audit` が `kube-audit-admin` の何倍か（ガイドの「`kube-audit-admin` で十分、コストも抑えられる」の裏付け）
- [ ] **C-5** `kube-audit-admin` には get / list が無い
  - 見るもの: `verbs-AKSAuditAdmin.json`
  - 期待: `get` と `list` が 0 件。`watch` が残るかどうかも記録（KHI は無視するので問題にはならない）
- [ ] **C-6** 列名がそろっている
  - 見るもの: `schema-AKSAuditAdmin.json` / `schema-AKSAudit.json`
  - 期待: 次の列がすべてある（PR #1 の `bag_pack`、PR #2 の `kql.go`、PR #3 の `aksAuditTableColumns` が使う列）:
    `AuditId`, `Level`, `Stage`, `RequestUri`, `Verb`, `User`, `ImpersonatedUser`, `SourceIps`, `UserAgent`,
    `ObjectRef`, `ResponseStatus`, `RequestObject`, `ResponseObject`, `RequestReceivedTime`, `StageReceivedTime`, `Annotations`, `_ResourceId`, `TimeGenerated`
  - 型も記録（`ObjectRef` などが `dynamic` か `string` か、`StageReceivedTime` が `datetime` か）
- [ ] **C-7** dynamic 列の中のキー名が camelCase
  - 見るもの: `dynamic-keys-AKSAuditAdmin.json`
  - 期待: `ObjectRef` に `resource` / `namespace` / `name` / `apiGroup` / `apiVersion` / `subresource`、
    `User` に `username` / `groups`、`ResponseStatus` に `code`
  - ここがずれていると、KHI ではリソース名が `unknown`、名前空間が `cluster-scope` ばかりになります（3 つの PR 共通の最重要項目）
- [ ] **C-8** `StageReceivedTime` は監査イベントの `stageTimestamp` と同じ値
  - 見るもの: `rs-vs-diag.json` の `stageTimeMismatch` / `requestTimeMismatch`、`rs-vs-diag-samples.json`
  - 期待: 0。`log_s`（生の JSON）の `stageTimestamp` と、リソース固有テーブルの `StageReceivedTime` を同じ `auditID` で突き合わせています
  - あわせて `stage-time-AKSAuditAdmin.json` の `nullStageReceivedTime` が 0 であること（PR #3 は空なら `TimeGenerated` で代用）
- [ ] **C-9** リソース固有テーブルと `AzureDiagnostics` に同じイベントが入っている
  - 見るもの: `rs-vs-diag.json` の `both` / `onlyResourceSpecific` / `onlyAzureDiagnostics` と、`objectRefMismatch` / `userMismatch` / `statusCodeMismatch`
  - 期待: 片側だけのイベントはほぼ無い（時間範囲の端のずれ程度）。値の不一致は 0
- [ ] **C-10** `Stage` の値
  - 見るもの: `stage-time-AKSAuditAdmin.json` の `Stage` 列
  - 期待: `ResponseComplete` という文字列がそのまま入っている（3 つの PR とも `ResponseComplete` だけを使う）。`RequestReceived` / `ResponseStarted` / `Panic` があれば件数も記録
- [ ] **C-11** 大きなオブジェクトの扱い
  - 見るもの: `too-big-AKSAuditAdmin.json`、`diag-big-objects.json`、`diag-log-s-health.json`
  - 記録: `big-12000`（約 16KB）〜`big-520000`（約 690KB）のどのサイズから `RequestObject` / `ResponseObject` が
    `skipped-too-big-size-object` になるか。`AzureDiagnostics.log_s` は切れて壊れた JSON になるのか（`broken` > 0）、
    同じマーカーに置き換わるのか（`skippedTooBig` > 0）、`maxLen` はいくつか
- [ ] **C-12** Secret の監査レベル
  - 見るもの: `workload-AKSAuditAdmin.json` の `secrets` 行、`sample-AKSAuditAdmin.json`
  - 記録: `Level` が `Metadata` で本文が無いか（KHI の表示がメタデータだけになるのが正しい挙動）

#### PR #1（OSS アップロードモードの手順書）

- [ ] **1-1** ガイドのルート A のクエリがそのまま動く
  - 手順 5 の `export` で `out/export/pr1-route-a.jsonl` ができ、`read_by_khi` が 0 より大きい
- [ ] **1-2** `az monitor log-analytics query` の出力で dynamic 列が文字列になるか
  - 見るもの: `out/export/pr1-route-a.raw.json` の `line` が文字列かオブジェクトか（ガイドは両方に対応する `jq` を書いている）
  - あわせて、拡張機能の追加（`az extension add --name log-analytics`）が必要だったかを記録
- [ ] **1-3** ルート B（`AzureDiagnostics.log_s`）
  - `pr1-route-b.jsonl` と `pr1-route-b.clean.jsonl` の行数が同じ（違えば壊れた行がある＝C-11 の切り捨て）
- [ ] **1-4** ルート C（ストレージ BLOB）
  - `export` の最後に表示される BLOB のパスが、ガイドの
    `resourceId=/SUBSCRIPTIONS/.../y=YYYY/m=MM/d=DD/h=HH/m=00/PT1H.json` と同じ形か
  - 1 行目の表示で、BLOB が「1 行 1 レコードの JSON」で `properties.log` に文字列で監査イベントが入っているか
    （`{"records":[...]}` の形ではないか）
  - `pr1-route-c.jsonl` ができて `read_by_khi` が 0 より大きい
- [ ] **1-5** KHI で表示できる（手順 6-A）
- [ ] **1-6** ルート A / B / C で `read_by_khi` の件数がほぼ同じ

#### PR #2（Log Analytics 直接クエリ）

- [ ] **2-1** PR #2 が組み立てる KQL がエラーなく動く
  - 見るもの: `check` のログに出る「PR #2 query on ...」の行数（4 テーブル分）。失敗すれば `out/checks/pr2-query-*.json.err`
  - 期待: `AuditLog parses as JSON` の件数が行数と同じ
- [ ] **2-2** `_ResourceId` の照合
  - 見るもの: `resourceid-AKSAuditAdmin.json`、`diag-categories.json`
  - 期待: `pr2SuffixMatch` が true（`_ResourceId` が小文字でも大文字でも `endswith` は大文字小文字を区別しない）。`pr1FullIdMatch` も true
- [ ] **2-3** `AzureDiagnostics` の `Category` の値
  - 見るもの: `diag-categories.json`
  - 期待: `kube-audit-admin` / `kube-audit` が小文字のまま（PR #2 は `Category ==` で大文字小文字を区別して比べている）
- [ ] **2-4** 認証と権限
  - `az login` したターミナルから KHI を起動して、クエリが通るか（`DefaultAzureCredential` が Azure CLI の資格情報を使う）
  - 余裕があれば、ワークスペースに `Log Analytics Reader` だけを付けたユーザーでも通るか
- [ ] **2-5** KHI で表示できる（手順 6-B）。4 種類のテーブル指定それぞれで
- [ ] **2-6** 時間範囲の端
  - ワークロードの最後のフェーズ（cleanup）直後を End time にして実行し、Namespace の削除が表示されるか。
    C-3 の遅れより短い間隔だと取りこぼすはずなので、その場合は README に注意書きが必要
- [ ] **2-7** PR #1 ルート A と同じ結果になる
  - 同じ時間範囲で、PR #1 ルート A のアップロード結果と PR #2 の結果のリソース一覧・リビジョン数を見比べる
- [ ] **2-8**（任意）部分結果と分割
  - `ENABLE_KUBE_AUDIT=true` の `AKSAudit` で長い時間範囲（例: 24h）を指定し、ログに `splitting the query window` が出ても最後まで完了するか

#### PR #3（エクスポートファイルの読み込み）

`export` で書き出したファイルを、それぞれ KHI にアップロードします（手順 6-C）。

- [ ] **3-1** `az monitor log-analytics query` の出力（`pr3-AKSAuditAdmin-cli.json`、`pr3-AKSAudit-cli.json`）を読める
- [ ] **3-2** クエリ REST API の出力（`pr3-AKSAuditAdmin-rest.json`、`{"tables":[...]}` 形式）を読める
- [ ] **3-3** `AzureDiagnostics` の行（`pr3-AzureDiagnostics-cli.json`）を読める
- [ ] **3-4** ストレージの BLOB（`out/export/blobs/.../PT1H.json` 1 つ、および連結した `pr3-blobs-kube-audit-admin.json`）を読める
- [ ] **3-5** ポータルからのエクスポート
  - ポータルの「ログ」で `AKSAuditAdmin | where TimeGenerated > ago(2h)` を実行し、「エクスポート」で出せる形式を確認。
    JSON が無く CSV / Excel だけなら、README の「ポータルの JSON エクスポート」の記述を直す必要がある（CSV には未対応）
- [ ] **3-6** `skipped-too-big-size-object` の行
  - C-11 で見つかった行のリソース（`big-*` ConfigMap）が KHI でどう見えるか。本文なしでもタイムラインに出て、エラーにならないこと
- [ ] **3-7** 3-1〜3-4 で表示されるリソースとリビジョン数がほぼ同じ
- [ ] **3-8**（任意）大きなファイル
  - `pr3-AKSAudit-cli.json` のサイズを記録し、アップロードと検証にかかった時間を記録（検証時にファイル全体をメモリに読む実装のため）

### 手順 5. KHI に読ませるファイルを書き出す

```bash
scripts/collect.sh export
```

`out/export/` に次のファイルができます。最後に各ファイルの件数が表示されます。

| ファイル | 使う PR | 中身 |
| --- | --- | --- |
| `pr1-route-a.jsonl` | #1 | ガイドのルート A（`AKSAuditAdmin` を `bag_pack` で組み直し） |
| `pr1-route-b.jsonl` / `.clean.jsonl` | #1 | ガイドのルート B（`log_s`）／壊れた行を除いたもの |
| `pr1-route-c.jsonl` | #1 | ガイドのルート C（BLOB の `properties.log`） |
| `pr3-AKSAuditAdmin-cli.json` など | #3 | テーブルの生の行（CLI 形式） |
| `pr3-AKSAuditAdmin-rest.json` など | #3 | テーブルの生の行（REST API 形式） |
| `pr3-AzureDiagnostics-cli.json` | #3 | `AzureDiagnostics` の生の行 |
| `pr3-blobs-kube-audit-admin.json`、`blobs/` | #3 | ストレージの BLOB（連結したもの／元のファイル） |

### 手順 6. KHI で確認する

各モードで、次の「期待される表示」と見比べます。時刻は `out/workload-timeline.tsv` を見ると、どのフェーズの操作か分かります。

**期待される表示（共通）**

- `khi-e2e` 名前空間に `deployments/web`、`replicasets`（複数リビジョン）、`pods`、`configmaps/web-config`、`services/web`、
  `jobs/hello`、`secrets/app-secret`、`configmaps/big-*`、`widgets/sample`（`e2e.khi.example.com`）がある
- `deployments/web` で replicas 3 → 5 → 2、イメージ v1 → v2 → v1 の変化がリビジョンとして見える
- `deployments/bad-image` と `pods/crashloop` が見え、最後に削除されている
- 名前空間 `khi-e2e` の削除が見える（`--keep` を付けなかった場合）
- リソース名が `unknown` ばかり、名前空間が `cluster-scope` ばかりになっていない（なっていたら C-7 を見直す）

#### 6-A. PR #1（リリース版 KHI のまま）

```bash
docker run --rm -p 127.0.0.1:8080:8080 gcr.io/kubernetes-history-inspector/release:latest
```

1. `http://localhost:8080` を開き「New Inspection」→「OSS Kubernetes Log Files」
2. `out/export/pr1-route-a.jsonl` をアップロードして「Run」→「Open」
3. ルート B（`pr1-route-b.clean.jsonl`）、ルート C（`pr1-route-c.jsonl`）でも同じことをする

#### 6-B / 6-C. PR #2・PR #3（ブランチからビルド）

PR #2 と PR #3 は競合なくマージできることを確認済みなので、ローカルで 1 つのブランチにまとめてビルドします。

```bash
git fetch origin
git switch -c local/aks-verify origin/main
git merge --no-edit origin/claude/project-thread-1obf3n   # PR #2
git merge --no-edit origin/claude/project-thread-n2abbh   # PR #3
make setup      # 初回のみ。npm パッケージとコード生成
make build      # ./khi ができる
az login        # PR #2 用。KHI と同じターミナルで
./khi           # http://localhost:8080
```

PR #2 は `DefaultAzureCredential` を使うので、`az login` したターミナルで直接 `./khi` を動かすのが簡単です
（Docker コンテナの中には Azure CLI の資格情報が無いため）。

**6-B. PR #2**: 「New Inspection」→「Azure Kubernetes Service (Log Analytics)」

| 項目 | 入力 |
| --- | --- |
| Log Analytics workspace ID | `AKSAudit` / `AKSAuditAdmin` のときは `out/env.sh` の `WS_RS_GUID`、`AzureDiagnostics:*` のときは `WS_DIAG_GUID` |
| Cluster name | `khi-e2e-aks` |
| Audit log table | `AKSAuditAdmin` → `AKSAudit` → `AzureDiagnostics:kube-audit-admin` → `AzureDiagnostics:kube-audit` の順に 4 回 |
| End time / Duration | `out/workload-window.sh` の `WORKLOAD_TO` に 15 分足した時刻 / ワークロードを覆う長さ（例: `1h`） |

**6-C. PR #3**: 「New Inspection」→「Azure Kubernetes Service (AKS) Audit Log Files」で、3-1〜3-4 のファイルを 1 つずつアップロードして実行

### 手順 7. 結果を記録する

下の結果欄を埋めて、PR のスレッドに貼ります（監査ログ本文は貼らないでください）。前提と違った項目は、どの PR のどこを直すかも書きます。

### 手順 8. 後片付け

```bash
scripts/down.sh
```

- [ ] リソースグループ `khi-e2e-rg` と `MC_khi-e2e-rg_khi-e2e-aks_<region>` が消えている
- [ ] `out/export/` を削除した（監査ログには機密情報が含まれ得る）

---

## 結果欄

| 項目 | 結果（OK / NG / 未実施） | メモ（実際の値、エラー文、直すべき PR と箇所） |
| --- | --- | --- |
| C-1 診断設定 | | |
| C-2 テーブル / コンテナ | | |
| C-3 取り込みの遅れ | | 平均 秒 / 最大 秒 |
| C-4 ログ量 | | AKSAudit MB / AKSAuditAdmin MB / AzureDiagnostics MB（経過 時間） |
| C-5 get/list が無い | | watch: あり / なし |
| C-6 列名 | | |
| C-7 dynamic 列のキー | | |
| C-8 StageReceivedTime | | |
| C-9 両モードの一致 | | |
| C-10 Stage の値 | | |
| C-11 大きなオブジェクト | | skipped になるサイズ: / log_s maxLen: |
| C-12 Secret の監査レベル | | |
| 1-1 ルート A | | |
| 1-2 CLI の出力形式 | | |
| 1-3 ルート B | | |
| 1-4 ルート C | | |
| 1-5 KHI 表示 | | |
| 1-6 ルート間の件数 | | A: / B: / C: |
| 2-1 KQL | | |
| 2-2 _ResourceId | | |
| 2-3 Category | | |
| 2-4 認証と権限 | | |
| 2-5 KHI 表示 | | |
| 2-6 時間範囲の端 | | |
| 2-7 PR #1 との一致 | | |
| 2-8 部分結果（任意） | | |
| 3-1 CLI 形式 | | |
| 3-2 REST 形式 | | |
| 3-3 AzureDiagnostics | | |
| 3-4 BLOB | | |
| 3-5 ポータルのエクスポート | | |
| 3-6 too-big の行 | | |
| 3-7 形式間の一致 | | |
| 3-8 大きなファイル（任意） | | サイズ: / 時間: |

## うまくいかないとき

| 症状 | 対処 |
| --- | --- |
| `up.sh` で VM サイズやクォータのエラー | `NODE_VM_SIZE=Standard_D4as_v5` など（4 vCPU 以上、B シリーズ以外）に変えるか、`LOCATION` を変える |
| `collect.sh check` で表がすべて `(no rows)` | ログがまだ届いていない。数分待つ。`FROM` / `TO` を指定して時間範囲を広げる |
| 途中からログが届かなくなった | ワークスペースの 1 日の取り込み上限（`DAILY_QUOTA_GB`）に達した可能性。ポータルのワークスペース →「使用量と推定コスト」で確認 |
| `cross-01` が `workspace()` のエラー | `law-diag` の読み取り権限が無い。リソースグループの Owner / Contributor で実行する |
| `export` で BLOB コンテナが無い | ストレージへの書き込みは Log Analytics より遅れることがある。しばらく待って `export` をやり直す |
| ストレージのキー取得で拒否される | サブスクリプションのポリシーで共有キーが無効化されている。`Storage Blob Data Reader` を自分に付け、`collect.sh` の `--account-key` を `--auth-mode login` に置き換える |
| 古いログが混ざる | 前回のワークスペースがソフト削除から復元された。`down.sh` で消し直すか、`PREFIX` を変えて作る |
