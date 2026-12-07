Language: [日本語]

# AKS (Azure Kubernetes Service) の監査ログを KHI で可視化する

このガイドでは、KHI に**手を加えずに**、既存の「OSS Kubernetes Log Files」モード（ファイルアップロード方式）を使って AKS クラスタの kube-apiserver 監査ログを可視化する手順を説明します。

流れは次の 3 ステップです。

1. AKS の診断設定で `kube-audit-admin` ログを Log Analytics ワークスペース（またはストレージアカウント）に送る
2. 生の監査イベント JSON を 1 行 1 イベントの JSONL ファイルとして取り出す
3. KHI にアップロードして実行する

> [!NOTE]
> 本文中で **【未検証】** と書いた箇所は、Azure の公式ドキュメントで確認しきれていない、または実環境で試していない推測を含みます。実際の出力を見て必要に応じて調整してください。

---

## 0. KHI が受け付けるファイル形式

アップロードモードの実装（`pkg/task/inspection/oss/k8s`）は、次の条件を満たす行だけを読み込みます。

| 条件 | 理由（実装上の根拠） |
| --- | --- |
| 1 行が 1 つの JSON オブジェクト（JSONL） | `JSONLineUploadFileVerifier` で各行を `json.Valid` で検証 |
| `"stage": "ResponseComplete"` | それ以外のステージの行は読み飛ばす（`reader_audit_file.go`） |
| `"stageTimestamp"` が RFC3339 形式の時刻 | ログのタイムスタンプとして使用 |
| `"kind": "Event"` | トップレベルの `kind` が `Event` の行のみ監査ログとして扱う（`extractor.go`） |
| `"objectRef"` を持つ | リソースを特定するために使用 |
| `verb` が `get` / `list` / `watch` 以外 | これらは無視される |

つまり、**kube-apiserver が出力する生の監査イベント（`audit.k8s.io/v1` の `Event`）そのまま**を 1 行ずつ並べたファイルが必要です。Azure 側でカラムに分解されている場合は、この形に組み立て直す必要があります（後述のルート A）。

その他に知っておくとよい点:

- `requestObject` / `responseObject` が含まれていると、リソースのマニフェスト変更履歴（リビジョン）が詳しく表示されます。含まれていない行はメタデータのみの表示になります。
- クラスタ名は常に `cluster` と表示されます（アップロードモードの仕様）。
- アップロード上限はデフォルト 1 GiB です（KHI 起動フラグ `--max-upload-file-size-in-bytes` で変更可能）。

---

## 1. 前提条件

- Azure CLI (`az`) がインストール済みで `az login` 済み
- [jq](https://jqlang.github.io/jq/)
- Docker（KHI をコンテナで動かす場合）
- 対象 AKS クラスタの診断設定を変更できる権限、および Log Analytics / ストレージを読み取れる権限

以下で使う変数を設定しておきます。

```bash
RG=<AKSクラスタのリソースグループ>          # MC_ で始まるノードリソースグループではない
AKS=<AKSクラスタ名>
AKS_ID=$(az aks show -g "$RG" -n "$AKS" --query id -o tsv)
```

---

## 2. 診断設定で `kube-audit-admin` を有効にする

AKS には監査ログのカテゴリが 2 つあります。

| カテゴリ | 内容 |
| --- | --- |
| `kube-audit` | すべての監査イベント。量が多くコストが高い |
| `kube-audit-admin` | `get` と `list` を除いた監査イベント |

KHI は `get` / `list` / `watch` を使わないので、**`kube-audit-admin` で十分**です。コストも大きく抑えられます。

送信先は次のどちらかを選びます。迷ったら **A（Log Analytics・リソース固有モード）** がおすすめです。

| ルート | 送信先 | 格納場所 |
| --- | --- | --- |
| A | Log Analytics（リソース固有モード） | `AKSAuditAdmin` テーブル（カラムに分解済み） |
| B | Log Analytics（Azure 診断モード） | `AzureDiagnostics` テーブルの `log_s` カラム（生 JSON 文字列） |
| C | ストレージアカウント | `insights-logs-kube-audit-admin` コンテナ内の BLOB |

### ルート A / B: Log Analytics に送る

```bash
WS_RG=<ワークスペースのリソースグループ>
WS=<ワークスペース名>
WS_ID=$(az monitor log-analytics workspace show -g "$WS_RG" -n "$WS" --query id -o tsv)

# ルート A: リソース固有モード（AKSAuditAdmin テーブル）
az monitor diagnostic-settings create \
  --name khi-audit \
  --resource "$AKS_ID" \
  --workspace "$WS_ID" \
  --export-to-resource-specific true \
  --logs '[{"category":"kube-audit-admin","enabled":true}]'

# ルート B を使う場合は --export-to-resource-specific を付けない（AzureDiagnostics テーブル）
```

ポータルの場合: AKS クラスタ →「監視」→「診断設定」→「診断設定を追加する」→ `Kubernetes Audit Admin Logs` にチェック →「Log Analytics ワークスペースへの送信」→ 送信先テーブルで「リソース固有」を選択 → 保存。

### ルート C: ストレージアカウントに送る

```bash
SA_ID=$(az storage account show -g <ストレージのRG> -n <ストレージアカウント名> --query id -o tsv)

az monitor diagnostic-settings create \
  --name khi-audit-storage \
  --resource "$AKS_ID" \
  --storage-account "$SA_ID" \
  --logs '[{"category":"kube-audit-admin","enabled":true}]'
```

> [!NOTE]
> 診断設定は**有効化した後のログだけ**が送られます。有効化後に調査したい操作（デプロイ、スケール、障害など）が起きるのを待つか、動作確認用に下記のような操作をしてください。ログが届くまで数分程度かかることがあります。
>
> ```bash
> az aks get-credentials -g "$RG" -n "$AKS"
> kubectl create deployment nginx --image nginx --replicas 3
> kubectl scale deployment nginx --replicas 5
> kubectl scale deployment nginx --replicas 1
> kubectl delete deployment nginx
> ```

---

## 3. 監査ログを JSONL として取り出す

### Log Analytics を使う場合の共通準備

`az monitor log-analytics query` はワークスペースの **ワークスペース ID（customerId, GUID）** を指定します。リソース ID ではない点に注意してください。

```bash
# 【未検証】環境によっては拡張機能の追加が必要
az extension add --name log-analytics --upgrade

WS_GUID=$(az monitor log-analytics workspace show -g "$WS_RG" -n "$WS" --query customerId -o tsv)
FROM="2026-12-07T00:00:00Z"   # 調べたい期間の開始 (UTC)
TO="2026-12-07T06:00:00Z"     # 調べたい期間の終了 (UTC)
```

> [!IMPORTANT]
> Log Analytics のクエリ API には 1 回で返せる行数・データ量の上限があります（目安として 50 万行 / 約 64 MB。**【未検証】最新の上限は Azure Monitor の「サービスの制限」ドキュメントを確認してください**）。件数が多い場合は `FROM`〜`TO` を短く区切って複数回実行し、出力ファイルを `cat` で結合してください。KHI は読み込み時に時刻順に並べ替えるので、結合順は問いません。クエリは `FROM` を含み `TO` を含まない範囲（`>=` と `<`）で絞り込んでいるので、前の回の `TO` を次の回の `FROM` にしても境界のイベントは重複しません（KHI は重複した行を取り除きません）。

### ルート A: `AKSAuditAdmin` テーブルから組み立て直す

`AKSAuditAdmin` テーブルは監査イベントを列に分解して保存しています（`AuditId`, `Stage`, `Verb`, `ObjectRef`, `RequestObject`, `ResponseObject`, `StageReceivedTime` など）。KHI が読める形にするため、KQL で元の監査イベントのフィールド名に戻して 1 つの JSON にまとめます。

`aks-audit.kql` を作成します。

```kusto
AKSAuditAdmin
| where TimeGenerated >= todatetime("{FROM}") and TimeGenerated < todatetime("{TO}")
| where _ResourceId =~ "{AKS_ID}"
| where Stage == "ResponseComplete"
| project line = bag_pack(
    "kind", "Event",
    "apiVersion", "audit.k8s.io/v1",
    "level", Level,
    "auditID", AuditId,
    "stage", Stage,
    "requestURI", RequestUri,
    "verb", Verb,
    "user", User,
    "sourceIPs", SourceIps,
    "userAgent", UserAgent,
    "objectRef", ObjectRef,
    "responseStatus", ResponseStatus,
    "requestObject", RequestObject,
    "responseObject", ResponseObject,
    "requestReceivedTimestamp", RequestReceivedTime,
    "stageTimestamp", StageReceivedTime,
    "annotations", Annotations)
```

実行して JSONL に変換します。

```bash
QUERY=$(sed -e "s|{FROM}|$FROM|" -e "s|{TO}|$TO|" -e "s|{AKS_ID}|$AKS_ID|" aks-audit.kql)

az monitor log-analytics query \
  --workspace "$WS_GUID" \
  --analytics-query "$QUERY" \
  -o json \
| jq -c '.[] | .line | if type == "string" then fromjson else . end' \
> aks_audit.jsonl
```

ポイント:

- `kind` と `apiVersion` は列として保存されていないため、固定値で補っています。**`kind: "Event"` が無いと KHI はその行を監査ログとして扱いません。**
- 【未検証】`ObjectRef` / `User` / `ResponseStatus` などの dynamic 列の中身は、元の監査イベントと同じキー名（`objectRef.namespace`, `objectRef.resource`, `objectRef.apiGroup`, `user.username`, `responseStatus.code` など、camelCase）で保存されていると想定しています。ポータルで `AKSAuditAdmin | take 1` を実行し、中身のキー名を確認してください。もし PascalCase などになっていた場合は、KHI はリソース名や名前空間を読めず `unknown` / `cluster-scope` と表示します。
- 【未検証】`az monitor log-analytics query` の出力では dynamic 型の列が JSON 文字列として返ることがあるため、`jq` で文字列なら `fromjson` するようにしています。
- `RequestObject` / `ResponseObject` は大きすぎる場合 `"skipped-too-big-size-object"` という文字列になり、空の場合は `null` になります。KHI はこれらも「本文あり」として扱うため、そのままだと正しい側の本文が使われなかったり、処理全体が失敗したりします。「4. 整形とアップロード前の確認」の整形手順で取り除いてください。片方だけ取り除かれた場合は、残ったもう片方の本文（リクエストまたはレスポンス）が使われます。
- `bag_pack()` が使えない古い環境では `pack()` に置き換えてください（同じ動作）。
- 【未検証】`AKSAuditAdmin` テーブルを **Basic ログ** プランにしている場合、使える KQL やクエリ料金に制約があります。うまく動かない場合は一時的に Analytics プランで試してください。

### ルート B: `AzureDiagnostics` テーブルの `log_s` をそのまま取り出す

Azure 診断モードでは、生の監査イベント JSON が `log_s` 列に文字列として入っています。Microsoft のサンプルクエリも `parse_json(log_s)` でこの列を読んでいます。

```bash
QUERY="AzureDiagnostics
| where TimeGenerated >= todatetime('$FROM') and TimeGenerated < todatetime('$TO')
| where Category == 'kube-audit-admin'
| where _ResourceId =~ '$AKS_ID'
| project log_s"

az monitor log-analytics query \
  --workspace "$WS_GUID" \
  --analytics-query "$QUERY" \
  -o json \
| jq -r '.[].log_s' \
> aks_audit.jsonl
```

ルート A と違い組み立て直しが不要なので、フィールド名のずれが起きにくいのが利点です。

> [!WARNING]
> 【未検証】`AzureDiagnostics` テーブルは列あたりのサイズ上限があり、大きな監査イベント（大きな `requestObject` を含むものなど）は `log_s` が途中で切れている可能性があります。切れた行は JSON として不正になり、KHI のアップロード検証で弾かれます。不正な行は「4. 整形とアップロード前の確認」の整形手順で取り除かれます。

### ルート C: ストレージアカウントの BLOB から取り出す

【未検証】診断ログは `insights-logs-kube-audit-admin` という名前のコンテナに、次のようなパスで 1 時間ごとの BLOB として保存されます。

```
insights-logs-kube-audit-admin/resourceId=/SUBSCRIPTIONS/<SUB>/RESOURCEGROUPS/<RG>/PROVIDERS/MICROSOFT.CONTAINERSERVICE/MANAGEDCLUSTERS/<AKS>/y=2026/m=12/d=07/h=01/m=00/PT1H.json
```

対象クラスタの、期間内の BLOB だけをダウンロードします。同じストレージアカウントに複数クラスタのログが入っている場合、他のクラスタの BLOB まで混ざると、KHI はすべてを同じクラスタ名 `cluster` として扱うため、同名リソースの履歴が混ざってしまいます。そのため、パターンは対象クラスタのリソース ID で絞り込み、毎回空のディレクトリにダウンロードします。

```bash
SA=<ストレージアカウント名>
# 【未検証】BLOB 名のリソース ID 部分は大文字になっている想定。実際の BLOB 名に合わせて調整する
AKS_ID_UPPER=$(echo "$AKS_ID" | tr '[:lower:]' '[:upper:]')

rm -rf aks-audit-blobs && mkdir aks-audit-blobs

az storage blob download-batch \
  --account-name "$SA" \
  --auth-mode login \
  --source insights-logs-kube-audit-admin \
  --destination aks-audit-blobs \
  --pattern "resourceId=${AKS_ID_UPPER}/y=2026/m=12/d=07/*"
```

何もダウンロードされない場合は、実際の BLOB 名を確認してパターンを合わせてください。

```bash
az storage blob list --account-name "$SA" --auth-mode login \
  --container-name insights-logs-kube-audit-admin --num-results 5 --query "[].name" -o tsv
```

【未検証】各 BLOB は 1 行 1 レコードの JSON で、生の監査イベントは `properties.log` に**文字列として**入っている想定です（`AzureDiagnostics` の `log_s` に相当）。まず 1 行見て構造を確認してください。

```bash
find aks-audit-blobs -name 'PT1H.json' | head -1 | xargs head -c 2000
```

構造が想定どおりなら、次のコマンドで JSONL にします。

```bash
find aks-audit-blobs -name 'PT1H.json' -print0 \
| xargs -0 cat \
| jq -c '.properties.log | fromjson? // empty' \
> aks_audit.jsonl
```

`properties.log` が文字列でなくオブジェクトの場合は、`fromjson? // empty` の部分を `select(. != null)` に変えてください。

---

## 4. 整形とアップロード前の確認

### a. 整形する（どのルートでも実行）

どのルートで取り出した場合も、次のコマンドで整形してからアップロードします。

- JSON として不正な行（途中で切れた行など）を除外する
- `requestObject` / `responseObject` が `"skipped-too-big-size-object"` などの文字列や `null` の場合は、そのフィールドを削除する（オブジェクトと、パッチなどの配列は残す）

```bash
jq -R -c 'fromjson? // empty
  | del(.requestObject  | select(type != "object" and type != "array"))
  | del(.responseObject | select(type != "object" and type != "array"))' \
  aks_audit.jsonl > aks_audit.clean.jsonl
```

### b. 確認する

KHI に読み込ませる前に、ファイルの中身を軽く確認しておくと問題の切り分けが楽になります。KHI のアップロード検証は**物理的な 1 行ずつ**を JSON として検証するので、ここでも 1 行ずつ確認します（`jq -c .` は複数行にまたがる JSON も受け付けてしまうため、この確認には使えません）。

```bash
# 行数
wc -l aks_audit.clean.jsonl

# 1 行ずつ JSON として正しいか（何も出なければ OK。出た場合は行番号を表示）
jq -R -r 'select(test("\\S")) | input_line_number as $n
  | select((try fromjson catch null) == null) | "不正な行: \($n)"' aks_audit.clean.jsonl

# KHI が読む行数（stage=ResponseComplete かつ kind=Event かつ get/list/watch 以外）
jq -c 'select(.stage == "ResponseComplete" and .kind == "Event" and .objectRef != null
              and (.verb | IN("get","list","watch") | not))' aks_audit.clean.jsonl | wc -l

# 1 行の中身を確認（キー名が auditID / objectRef / stageTimestamp などになっているか）
head -1 aks_audit.clean.jsonl | jq .
```

3 つ目の数が 0 の場合、KHI のタイムラインには何も表示されません。キー名や `kind` を見直してください。

> [!CAUTION]
> 監査ログにはリクエスト・レスポンスの本文が含まれるため、機密情報が入っている場合があります。取り出したファイルの取り扱いには注意してください。

---

## 5. KHI で可視化する

### a. KHI を起動する

```bash
docker run --rm -p 127.0.0.1:8080:8080 gcr.io/kubernetes-history-inspector/release:latest
```

ブラウザで `http://localhost:8080` を開きます。

### b. Inspection を作成して実行する

1. 「New Inspection」をクリックします。
2. Inspection Type で **「OSS Kubernetes Log Files」** を選びます。
3. 「Audit Log Files」に 整形済みの `aks_audit.clean.jsonl` をドラッグ＆ドロップ（または Browse で選択）し、「Upload」をクリックします。
4. アップロードの検証が終わったら「Run」をクリックします。
5. 処理が終わったら「Open」でタイムラインを開きます。

操作の流れや画面は [OSS Kubernetes クラスタのガイド](./oss-kubernetes-clusters.md) の「6. KHI でログを可視化」と同じです。

---

## 6. うまくいかないとき

| 症状 | 考えられる原因と対処 |
| --- | --- |
| アップロード時にエラーになる | 不正な JSON 行がある。「4. 整形とアップロード前の確認」の整形を実行し、1 行ずつの確認で `不正な行` が出ないことを確かめる |
| 実行は成功するがタイムラインが空 | `stage` が `ResponseComplete` でない、`kind: "Event"` が無い、`objectRef` が無い、のいずれか。ルート A なら KQL の `bag_pack` を見直す |
| リソース名が `unknown`、名前空間が `cluster-scope` ばかり | `objectRef` の中のキー名が想定と違う（ルート A の【未検証】項目）。`head -1 aks_audit.clean.jsonl \| jq .objectRef` で確認 |
| 表示される期間がおかしい | `stageTimestamp` が RFC3339 形式でない。`jq -r .stageTimestamp aks_audit.clean.jsonl \| head` で確認 |
| ログが少ない・途中で切れている | クエリ API の上限に達した可能性。期間を区切って複数回取り出して結合する |
| Pod のコンテナログやノードのログが見えない | このモードは kube-apiserver の監査ログのみが対象。コンテナログ等は対象外 |

---

## 参考資料

- [AKSAuditAdmin テーブルのリファレンス (Microsoft Learn)](https://learn.microsoft.com/azure/azure-monitor/reference/tables/aksauditadmin)
- [AKSAuditAdmin のサンプルクエリ (Microsoft Learn)](https://learn.microsoft.com/azure/azure-monitor/reference/queries/aksauditadmin)
- [Monitor Azure Kubernetes Service (Microsoft Learn)](https://learn.microsoft.com/azure/aks/monitor-aks)：`kube-audit-admin` が `get` / `list` を除外すること、リソース固有モードと Azure 診断モードの違い、`parse_json(log_s)` のサンプルクエリ
- [Supported logs for Microsoft.ContainerService/managedClusters (Microsoft Learn)](https://learn.microsoft.com/azure/azure-monitor/reference/supported-logs/microsoft-containerservice-managedclusters-logs)
- [Kubernetes Auditing（監査イベントの形式）](https://kubernetes.io/docs/tasks/debug/debug-cluster/audit/)
