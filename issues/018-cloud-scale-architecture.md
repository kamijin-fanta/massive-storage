# クラウドスケール向けメタ/オブジェクトストレージ設計 (FoundationDB + SeaweedFS)

## 背景/目的

ローカルファイルのみで動作する現行実装を、クラウドプロバイダー水準でスケール可能な構成へ拡張する。メタデータは FoundationDB (KVS) で強整合・トランザクション管理し、オブジェクト本体は SeaweedFS File Server API 互換の Blob ストレージに保存することで、バケット数・オブジェクト数・アクセス数の増大に耐える。S3 互換 API のセマンティクス（ListObjectsV2/Versioning/Multipart 等）の性能とアトミック性を確保しつつ、既存のローカルモードも残す。

## スコープ

- 対象:
  - LocalFS のみで実装されているメタデータ永続化レイヤを、FoundationDB ベースのものも選択できる設計
  - Blob 保存レイヤを SeaweedFS File Server API ベースが選択可能な設計
  - S3 主要オペレーション（Put/Get/Delete/ListObjectsV2/Versioning/Multipart）のキー設計とトランザクション方針
  - スケーリング戦略、interface 設計（ローカル/分散両対応）、テスト/リペア/GC 戦略、互換性検討、代替案
  - 設定や起動オプションによるローカル/分散モード切替
- 対象外:
  - キャッシュ戦略
  - 実装コードの追加（本 issue は設計ドキュメント）

## 変更内容

### アーキテクチャ概要

- フロントエンド: stateless S3 API サーバを複数台水平スケール（LB 経由）。認証/署名/リクエスト整形は現行ロジックを踏襲。
- メタ: FoundationDB に bucket/object/version/multipart 状態を保存。トランザクションで整合性とアトミック更新を担保。
- Blob: SeaweedFS volume server 群にオブジェクト本体を保存。write/read は File Server API (PUT/GET/HEAD/DELETE) 経由で行い、Fid をメタに格納。
- ローカルモード: 既存 LocalFS 実装を維持し、コンフィグでメタ/Blob backend を切り替える。

### キー設計（FoundationDB; Tuple エンコード前提）

`prefixHash` は key を murmur3 等でハッシュ化し、バケットごとの hashSettings（世代配列）を参照して分散する。prefixHash の表現はハッシュ値を上位から切り出した固定長 HEX（小文字、bits を 4bit 単位で切り上げ）とする。キーとボディの項目を縦持ちで整理する。

#### bucket

| IN | 名前 | 型 | 説明 | 例 |
| --- | --- | --- | --- | --- |
| Key | `"bucket"` | 固定値 | キースペースプレフィックス | bucket |
| Key | bucket | string | バケット名 | photos |
| Body | versioning | enum | Versioning の状態 (`Enabled/Suspended`) | Enabled |
| Body | hashSettings | array | `[{gen:uint8,bits:uint8,active:bool,since:timestamp}]` で世代ごとの分散設定を保持 | `[{gen:1,bits:8,active:true,since:2024-02-01T12:00:00Z}]` |
| Body | createdAt | timestamp | バケット作成時刻 | 2024-02-01T12:00:00Z |

#### obj

| IN | 名前 | 型 | 説明 | 例 |
| --- | --- | --- | --- | --- |
| Key | `"obj"` | 固定値 | キースペースプレフィックス | obj |
| Key | bucket | string | バケット名 | photos |
| Key | prefixHash | string | ハッシュ済みプレフィックス | p0 |
| Key | key | string | オブジェクトキー | 2024/01/img.jpg |
| Body | latestVersionId | string | 最新 versionId (`"null"` は versioning 無効) | vA |
| Body | size | int64 | 最新サイズ (bytes) | 4194304 |
| Body | etag | string | 最新 ETag | abc123 |
| Body | storageClass | string | Storage class | STANDARD |
| Body | deleteMarker | bool | 最新が delete marker かどうか | false |
| Body | modTime | timestamp | 最新の更新時刻 | 2024-02-01T12:00:00Z |

#### ver

| IN | 名前 | 型 | 説明 | 例 |
| --- | --- | --- | --- | --- |
| Key | `"ver"` | 固定値 | キースペースプレフィックス | ver |
| Key | bucket | string | バケット名 | photos |
| Key | prefixHash | string | ハッシュ済みプレフィックス | p0 |
| Key | key | string | オブジェクトキー | 2024/01/img.jpg |
| Key | versionId | string | バージョン ID。versioning 無効時は `"null"` | vA |
| Body | blobLocator | string | SeaweedFS Fid などの実体参照 | Fid123 |
| Body | userMeta | map[string]string | ユーザメタデータ | `{"x-amz-meta-color":"blue"}` |
| Body | etag | string | バージョンの ETag | abc123 |
| Body | size | int64 | バージョンサイズ (bytes) | 4194304 |
| Body | contentType | string | MIME タイプ | image/jpeg |
| Body | deleteMarker | bool | delete marker の有無 | false |
| Body | createdAt | timestamp | バージョン作成時刻 | 2024-02-01T12:00:00Z |

#### latest

| IN | 名前 | 型 | 説明 | 例 |
| --- | --- | --- | --- | --- |
| Key | `"latest"` | 固定値 | キースペースプレフィックス | latest |
| Key | bucket | string | バケット名 | photos |
| Key | prefixHash | string | ハッシュ済みプレフィックス | p0 |
| Key | key | string | オブジェクトキー | 2024/01/img.jpg |
| Body | latestVersionId | string | 最新の versionId (`"null"` 可) | vA |

#### mpu

| IN | 名前 | 型 | 説明 | 例 |
| --- | --- | --- | --- | --- |
| Key | `"mpu"` | 固定値 | キースペースプレフィックス | mpu |
| Key | bucket | string | バケット名 | photos |
| Key | prefixHash | string | ハッシュ済みプレフィックス | p0 |
| Key | key | string | オブジェクトキー | 2024/01/img.jpg |
| Key | uploadId | string | MPU UploadId | u1 |
| Key | partNumber | int (optional) | MPU パーツ番号。セッション行では未設定 | 1 |
| Body | state | string | セッションの状態 (initiated/aborted/completed) | initiated |
| Body | initiatedAt | timestamp | セッション開始時刻（セッション行のみ） | 2024-02-01T12:00:00Z |
| Body | blobLocator | string | パーツの Fid などの実体参照（パーツ行のみ） | FidPart1 |
| Body | etag | string | パーツの ETag（パーツ行のみ） | abc123part |
| Body | size | int64 | パーツサイズ (bytes)（パーツ行のみ） | 5242880 |
| Body | lastModified | timestamp | パーツの更新時刻（パーツ行のみ） | 2024-02-01T12:10:00Z |

#### ver-part

| IN | 名前 | 型 | 説明 | 例 |
| --- | --- | --- | --- | --- |
| Key | `"ver-part"` | 固定値 | キースペースプレフィックス | ver-part |
| Key | bucket | string | バケット名 | photos |
| Key | prefixHash | string | ハッシュ済みプレフィックス | p0 |
| Key | key | string | オブジェクトキー | 2024/01/img.jpg |
| Key | versionId | string | MPU Complete 後に確定した versionId | vA |
| Key | byteOffsetStart | int64 | 先頭からのオフセット（パーツ境界） | 0 |
| Body | blobLocator | string | パーツ実体の参照 | FidPart1 |
| Body | partNumber | int | 対応するパーツ番号 | 1 |
| Body | size | int64 | パーツサイズ (bytes) | 5242880 |
| Body | etag | string | パーツの ETag | abc123part |

#### ver-list

| IN | 名前 | 型 | 説明 | 例 |
| --- | --- | --- | --- | --- |
| Key | `"ver-list"` | 固定値 | キースペースプレフィックス | ver-list |
| Key | bucket | string | バケット名 | photos |
| Key | prefixHash | string | ハッシュ済みプレフィックス | p0 |
| Key | key | string | オブジェクトキー | 2024/01/img.jpg |
| Key | versionSortKey | string | 作成時刻 + versionId をソートキー化 | 20240201T120000Z#vA |
| Body | versionId | string | versionId への参照 | vA |

#### gc

| IN | 名前 | 型 | 説明 | 例 |
| --- | --- | --- | --- | --- |
| Key | `"gc"` | 固定値 | キースペースプレフィックス | gc |
| Key | bucket | string | バケット名 | photos |
| Key | prefixHash | string | ハッシュ済みプレフィックス | p0 |
| Key | key | string | オブジェクトキー | 2024/01/img.jpg |
| Key | kind | string | gc 対象種別 (aborted-mpu/delete-marker 等) | aborted-mpu |
| Key | id | string | 対象識別子（uploadId や versionId 等） | u1 |
| Body | registeredAt | timestamp | キュー登録時刻 | 2024-02-01T12:20:00Z |
| Body | target | string | 対象 Blob 参照や追加情報 | FidOrUploadId |

##### キー設計補足

- ハッシュ世代の扱い: `hashSettings` は `{gen,bits,active,since}` を配列で保持。書き込みは `active=true` かつ最大 gen の設定を使用。読み込みは `active=true` の複数世代を許容し、ヒットしなければ最新 gen をフォールバック。旧世代の削除/TTL は本 issue では積み残し（移行完了後に整理方針を決める）。
- prefixHash フォーマット: murmur3(key) の上位 bit を 4bit 切り上げで HEX（小文字）化し固定長化。例: 8bit=2桁、12bit=3桁。
- トークン: ListObjectsV2 continuation-token = base64url(`bucket|prefixHash|key`)。ListObjectVersions は base64url(`bucket|prefixHash|key|versionSortKey`)。区切りは `|` 固定。
- Versioning 無効時: `("latest", bucket, prefixHash, key)="null"`、`("ver", bucket, prefixHash, key, "null")` を参照し GET/HEAD する。
- MPU 行の必須項目: セッション行は partNumber 未設定かつ state/initiatedAt 必須。パーツ行は partNumber 必須、state/initiatedAt なし、blobLocator/etag/size/lastModified 必須。
- versionSortKey: UTC の `yyyyMMddTHHmmssZ` + `#` + versionId で一意化。delete marker も同形式に格納。
- GC kind の例: aborted-mpu/delete-marker/orphan-blob 等。デフォルトではライフサイクル設定がない限り delete marker は残し、明示削除や期限到来でキュー投入。
- SeaweedFS write 後に FDB Tx が失敗した場合は該当 Fid を `gc` に即時登録し、バックグラウンドで DELETE。

### オペレーション別の処理

- PutObject: SeaweedFS に書き込み → Fid/etag/size を取得 → FDB Tx で `ver` 追加、`obj` と `latest` を更新。Versioning 有効時は新 versionId、無効時は `null` を上書き。
- GetObject: `latest` または指定 versionId を取得 → `ver` から blobLocator → SeaweedFS GET。deleteMarker の場合は 404。
- DeleteObject: versionId 未指定 & versioning 有効 → delete marker 版の `ver` 追加し `latest` を切り替え。versionId 指定 or 無効 → 対象 `ver` を Tombstone マークし GC キュー登録。
- ListObjectsV2: prefix/prefixHash で `obj` をスロット横断レンジスキャン。キー順 = Lexicographic を前提に delimiter, continuation-token を算出。CommonPrefixes は各スロット並列スキャンで抽出しマージ。
- ListObjectVersions: `ver-list` をレンジスキャンし、`latest` を参照して IsLatest を付与。deleteMarker も同一空間に格納。
- Multipart Upload: Create → `mpu` にセッション作成。UploadPart → SeaweedFS PUT, `mpu` パーツを upsert。Complete → parts を順序チェックし byteOffset を計算して `ver-part` マニフェストを生成、SeaweedFS への再書き込みなしで `ver`/`obj`/`latest` を Tx 更新。GET/Range GET は `ver-part` を順次読み出してストリーム。Abort → `mpu` 範囲削除 + Blob GC キュー登録。

### スケーリング設計

- バケット数: `bucket` キースペースは低頻度更新。FDB の replication factor で耐障害性を確保。
- オブジェクト数: `prefixHash`（例: murmur3(key)[0:1]）でホットプレフィックスを分散し、range scans の幅を抑制。FDB の自動分割で分散。
- アクセス数: フロントエンドは stateless でオートスケール。SeaweedFS は volume server を水平増設、マスターがボリュームをバランス。FDB クライアント側で locality-aware read。
- メタ/Blob 分離: 書き込みは「SeaweedFS→FDB Tx」の順で、FDB 失敗時は Blob の遅延削除を GC キューで回収。

### パフォーマンス/スケール上の課題と対策

- キー分散の動的制御: `prefixHash` をバケット単位で可変（例: 4bit/8bit/12bit）とし、複数世代の hashSettings 配列を `("bucket", bucket)` に保持する。世代を上げる際は新設定を追加して active を切り替え、新ハッシュで書き込み + 旧スロットをバックグラウンド移行（デュアルリード許容）。
- ホットプレフィックス: 可変 `prefixHash` を 1byte→2byte に昇格、または特定プレフィックスを `("hot-prefix", bucket, prefix)` に列挙し追加分散。
- トランザクションサイズ/衝突: FDB は 10MB/Tx 制限。List/Versioning は snapshot read + streaming、write Tx は `latest`/`obj`/`ver` の最小セットに限定。Multipart Complete は parts のメタ読みを snapshot read で分離。
- Range Scan コスト: ListObjectsV2/Versions では `prefixHash` ごとに最大 `MaxKeys` まで取得し、continuation-token を返す。`ver-list` のソートキーを前方一致で圧縮し key-length を抑制。
- CommonPrefixes の性能: スロット数を限定（例: 16〜32）し、並列スキャン + 前方一致フィルタで抽出。ホット prefix は「prefix override table」で追加分散し、必要に応じて `("prefix-dir", bucket, delimiterPrefix)` のインデックスをバックグラウンド構築。
- 高頻度 Delete/Put の競合: `latest` キーがホットになる場合、versionstamped key による直列化や 200/409 応答の方針を検討し短期リトライで吸収。
- 大量小オブジェクト: SeaweedFS の needle/volume サイズを調整し Small File Aggregation を有効化。メタ側では small object 専用の prefixHash を増やして分散。
- 大オブジェクト/帯域: SeaweedFS のレプリカ/Placement を AZ 内で配置。multipart を推奨し、Complete 時は `ver-part` マニフェストのみでメタ更新することで追加 I/O を抑制。リードはパーツ並列ストリームで帯域確保。
- List レイテンシ悪化: `obj` インデックスに二次ソートを持たせずキー順のみでページ分割。prefix の head/tail でキャッシュレスに動作させ、遅延は continuation-token で吸収。
- GC/バックプレッシャ: `gc` キュー処理をメータリングし SeaweedFS DELETE をスロットル。FDB の Watch で大規模削除をワーカーに通知。
- フロントエンドのコネクション数/ヘッドオブライン: HTTP keep-alive と connection pooling をサーバ/SDK 両方で有効化し、LB でスパイクを平滑化。

### interface 設計（ローカル/分散切替を前提）

- ストレージレイヤは「MetaStore」「BlobStore」を分離し、現行 LocalFS は adapter で両方をローカル実装する。分散版は FDBMetaStore + SeaweedBlobStore を注入し、呼び出し側の変更を最小化。
- 簡易シグネチャ案（必要最小限のスニペット）:

```go
type MetaStore interface {
    PutObject(ctx context.Context, bucket, key string, input PutObjectMetaInput) (VersionInfo, error)
    GetObject(ctx context.Context, bucket, key, versionID string) (ObjectMeta, error)
    DeleteObject(ctx context.Context, bucket, key, versionID string, withDeleteMarker bool) (VersionInfo, error)
    ListObjectsV2(ctx context.Context, bucket string, opt ListObjectsV2Opts) (ListObjectsV2Result, error)
    ListObjectVersions(ctx context.Context, bucket string, opt ListObjectVersionsOpts) (ListObjectVersionsResult, error)
    PutBucketVersioning(ctx context.Context, bucket string, status VersioningStatus) error
    MultipartStore
}

type BlobStore interface {
    Put(ctx context.Context, r io.Reader, size int64, contentType string) (BlobLocator, string /*etag*/, error)
    Get(ctx context.Context, loc BlobLocator) (io.ReadCloser, error)
    Delete(ctx context.Context, loc BlobLocator) error
}
```

- アプリ起動時に `Mode=local|distributed` を config/env で切替。テストや単体実行では LocalFS をデフォルト維持。

### テスト方法（統合を含む）

- 単体: FDB/SeaweedFS をモックし、MetaStore/BlobStore インタフェース単位で go test。
- 統合: docker compose で FoundationDB クラスター（最小 3 プロセス）と SeaweedFS（master+volume+filer optional）を起動。S3 エンドポイントを立て、MinIO SDK / AWS SDK for Go v2 から既存シナリオ + versioning/multipart/list を実行。
- CI: integration タグを分離し、`go test ./... -tags=integration` で走らせる。compose は Makefile ターゲット `make up-cloud-stack` などで起動を想定。

### リペア/GC/定期ジョブ

- Aborted MPU/孤立 Blob を掃除する GC ワーカー（FDB の `gc` キー空間をスキャンし SeaweedFS DELETE）。
- DeleteMarker/旧バージョンのライフサイクルポリシー適用（設定が入るまで削除せず、手動/将来の設定に備えてキューイング）。
- SeaweedFS のボリュームバランス/レプリカ検証は SeaweedFS 側のスケジューラに委譲。必要に応じてヘルスチェックと自動再試行を追加。
- FDB の backup/restore 戦略は運用 Runbook で別途定義（本設計ではキー空間に前提を明記）。

### 既存 issue/実装との互換性

- S3 API セマンティクスは変更しない。ローカル実装のパス/テストは維持。
- Versioning/Multipart/ListObjectsV2 は issue 007/012/015 の要件を満たすよう MetaStore レイヤで同等動作を実装。
- 現行の CLI/エミュレーションは backend 切替のみで利用可能にする（追加設定がない場合は LocalFS）。

### 他の代替案

- TiKV (KV) + SeaweedFS、あるいは Ceph RADOS 単独でメタ/データを統合する構成。
- FoundationDB + オブジェクト本体も FDB Blob Granules へ置く構成（SeaweedFS を使わず単一基盤に寄せる）。
- Postgres/Btree でメタを保持し、GCS/S3 互換 Blob へ PUT/GET する構成（管理容易だがトランザクション性能・スケールで劣る）。

## 受け入れ条件

- [x] FoundationDB/SeaweedFS を前提にしたメタ/Blob 分離アーキテクチャが記述されている
- [x] ListObjectsV2/Versioning/Multipart を含むキー設計とトランザクション方針、および具体例が示されている
- [x] スケーリング戦略・ローカル/分散切替の interface 方針・テスト/GC 方針が網羅されている
- [x] 想定されるパフォーマンス課題と対策が列挙されている
- [x] 既存機能との互換性と代替案の記述がある

## テスト

- [x] 単体テスト・統合テストの実行方針が整理されている（compose 起動と SDK 経由の検証を含む）

## 補足

- キャッシュ戦略は本スコープ外。後続 issue で検討。

## ステータス

Status: TODO
