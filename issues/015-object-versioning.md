# Object Versioning の実装

## 背景/目的
Object Versioning は、S3 バケット内のオブジェクトの複数バージョンを保持する機能です。
これにより、以下のメリットがあります：
- 誤削除からの保護（削除マーカーによる論理削除）
- オブジェクトの履歴管理
- 以前のバージョンへの復元
- データの完全性とコンプライアンス要件への対応

現在の実装では、オブジェクトを上書きすると前のバージョンが失われ、削除すると完全に消えてしまいます。
AWS S3 との完全な互換性を持つためには、バージョニング機能の実装が必要です。

## スコープ
- 対象:
  - バケットのバージョニング設定（Enabled/Suspended）
  - PutBucketVersioning API
  - GetBucketVersioning API
  - オブジェクトの複数バージョン保存
  - PutObject でのバージョン生成
  - GetObject でのバージョン指定取得
  - DeleteObject での削除マーカー
  - ListObjectVersions API
  - バージョン ID の生成とメタデータ管理
  - 統合テストの追加

- 対象外:
  - MFA Delete（将来の拡張）
  - オブジェクトロック（将来の拡張）
  - レプリケーション（将来の拡張）

## Object Versioning の仕様

### バージョニングの状態
- **Unversioned** (デフォルト): バージョニング無効（null version のみ）
- **Enabled**: バージョニング有効（新しいバージョンが作成される）
- **Suspended**: バージョニング一時停止（null version に戻る）

### バージョン ID
- 128-bit のランダムな ID（例: `3/L4kqtJlcpXroDTDmJ+rmSpXd3dIbrHY+MTRCxf3vjVBH40Nr8X8gdRQBpUMLUo`）
- Base64 エンコード
- `null` は特殊な ID（バージョニング無効時のオブジェクト）

### 主要な API

#### 1. PutBucketVersioning
バケットのバージョニング設定を変更します。

**リクエスト**:
```http
PUT /{bucket}?versioning HTTP/1.1
Content-Type: application/xml

<?xml version="1.0" encoding="UTF-8"?>
<VersioningConfiguration>
    <Status>Enabled</Status>
</VersioningConfiguration>
```

**レスポンス**: 200 OK

#### 2. GetBucketVersioning
バケットのバージョニング設定を取得します。

**リクエスト**:
```http
GET /{bucket}?versioning HTTP/1.1
```

**レスポンス**:
```xml
<?xml version="1.0" encoding="UTF-8"?>
<VersioningConfiguration>
    <Status>Enabled</Status>
</VersioningConfiguration>
```

#### 3. ListObjectVersions
バケット内のすべてのオブジェクトバージョンをリストします。

**リクエスト**:
```http
GET /{bucket}?versions HTTP/1.1
```

**レスポンス**:
```xml
<?xml version="1.0" encoding="UTF-8"?>
<ListVersionsResult>
    <Name>bucket-name</Name>
    <Prefix></Prefix>
    <KeyMarker></KeyMarker>
    <VersionIdMarker></VersionIdMarker>
    <MaxKeys>1000</MaxKeys>
    <IsTruncated>false</IsTruncated>
    <Version>
        <Key>object-key</Key>
        <VersionId>version-id-1</VersionId>
        <IsLatest>true</IsLatest>
        <LastModified>2024-01-01T00:00:00.000Z</LastModified>
        <ETag>"etag"</ETag>
        <Size>1024</Size>
        <Owner>...</Owner>
        <StorageClass>STANDARD</StorageClass>
    </Version>
    <DeleteMarker>
        <Key>deleted-object</Key>
        <VersionId>version-id-2</VersionId>
        <IsLatest>true</IsLatest>
        <LastModified>2024-01-01T01:00:00.000Z</LastModified>
        <Owner>...</Owner>
    </DeleteMarker>
</ListVersionsResult>
```

## 変更内容

### アーキテクチャ上の重要な決定

**既存メソッドの拡張方式を採用**:
- `PutObjectVersioned` のような専用メソッドは作らない
- 既存の `PutObject`, `GetObject`, `DeleteObject` を拡張
- Multipart Upload も自動的にバージョニング対応
- S3 API との完全な互換性を確保

### 1. ストレージレイヤーの拡張 (pkg/storage/types.go)

```go
// VersioningStatus represents the versioning state of a bucket
type VersioningStatus string

const (
    VersioningUnversioned VersioningStatus = "" // Default
    VersioningEnabled     VersioningStatus = "Enabled"
    VersioningSuspended   VersioningStatus = "Suspended"
)

// VersionInfo represents version metadata
type VersionInfo struct {
    VersionID      string
    IsLatest       bool  // 実行時に計算（永続化しない）
    IsDeleteMarker bool
}

// VersionMetadata represents metadata for a versioned object
type VersionMetadata struct {
    ContentType string            `json:"content_type"`
    ETag        string            `json:"etag"`
    Metadata    map[string]string `json:"metadata,omitempty"`
    VersionID   string            `json:"version_id"`
}

// DeleteMarkerMetadata represents metadata for a delete marker
type DeleteMarkerMetadata struct {
    IsDeleteMarker bool   `json:"is_delete_marker"`
    VersionID      string `json:"version_id"`
}

// ObjectInfo に追加
type ObjectInfo struct {
    // 既存のフィールド...
    VersionID    string
    IsLatest     bool  // 実行時に計算（永続化しない）
}

// Storage interface の変更
type Storage interface {
    // 既存のメソッド（バージョニング対応に拡張）
    PutObject(bucket, key string, reader io.Reader, size int64, contentType string, metadata map[string]string) (*ObjectInfo, error)
    // → 内部でバージョニング状態を確認し、自動的にバージョンIDを生成・返す
    // → ObjectInfo.VersionID にバージョンIDを含める

    GetObject(bucket, key string, versionID string) (io.ReadCloser, *ObjectInfo, error)
    // → versionID パラメータを追加（空文字列 "" の場合は最新バージョンを取得）

    DeleteObject(bucket, key string, versionID string) error
    // → versionID パラメータを追加（空文字列 "" の場合は削除マーカー作成）
    // → レスポンスヘッダーで x-amz-delete-marker と x-amz-version-id を返す

    CompleteMultipartUpload(bucket, key, uploadID string, parts []CompletedPart) (*ObjectInfo, error)
    // → 内部でバージョニング状態を確認し、ObjectInfo.VersionID を返す

    // バージョニング専用メソッド
    PutBucketVersioning(bucket string, status VersioningStatus) error
    GetBucketVersioning(bucket string) (VersioningStatus, error)
    ListObjectVersions(bucket, prefix, keyMarker, versionIDMarker string, maxKeys int) ([]ObjectInfo, []VersionInfo, bool, error)
}
```

### 2. バージョン ID 生成 (pkg/storage/version.go - 新規ファイル)

```go
package storage

import (
    "crypto/rand"
    "encoding/base64"
)

// GenerateVersionID generates a unique version ID
func GenerateVersionID() (string, error) {
    // 128-bit ランダム ID を生成
    b := make([]byte, 16)
    if _, err := rand.Read(b); err != nil {
        return "", err
    }

    // Base64 エンコード（URL-safe）
    versionID := base64.URLEncoding.EncodeToString(b)
    return versionID, nil
}
```

### 3. LocalFS でのバージョニング実装 (pkg/storage/localfs.go)

#### パス生成ヘルパー
```go
func (fs *LocalFS) versioningConfigPath(bucket string) string {
    return filepath.Join(fs.dataDir, bucket, ".versioning")
}

func (fs *LocalFS) versionedObjectPath(bucket, key, versionID string) string {
    return filepath.Join(fs.dataDir, bucket, ".versions", key, versionID)
}
```

#### バージョニング設定
```go
func (fs *LocalFS) PutBucketVersioning(bucket string, status VersioningStatus) error {
    // バケット検証後、設定ファイルに status を書き込み
    configPath := fs.versioningConfigPath(bucket)
    return os.WriteFile(configPath, []byte(status), 0600)
}

func (fs *LocalFS) GetBucketVersioning(bucket string) (VersioningStatus, error) {
    // 設定ファイルから読み込み、存在しなければ VersioningUnversioned を返す
    configPath := fs.versioningConfigPath(bucket)
    data, err := os.ReadFile(configPath)
    if os.IsNotExist(err) {
        return VersioningUnversioned, nil
    }
    return VersioningStatus(data), err
}
```

#### オブジェクト操作（バージョニング対応に拡張）
```go
func (fs *LocalFS) PutObject(bucket, key string, reader io.Reader, size int64, contentType string, metadata map[string]string) (*ObjectInfo, error) {
    // バージョニング状態を確認
    versioningStatus, _ := fs.GetBucketVersioning(bucket)

    // バージョンID生成
    versionID := "null"
    if versioningStatus == VersioningEnabled {
        versionID, _ = GenerateVersionID()
    }

    // 1. データを .versions/{key}/{versionID}/data に保存
    // 2. メタデータを VersionMetadata として .versions/{key}/{versionID}/.meta に保存
    // 3. シンボリックリンク {bucket}/{key} を .versions/{key}/{versionID}/ に更新（アトミック）

    return &ObjectInfo{
        Key:       key,
        VersionID: versionID,
        // ... その他のフィールド
    }, nil
}

func (fs *LocalFS) GetObject(bucket, key string, versionID string) (io.ReadCloser, *ObjectInfo, error) {
    var targetDir string

    if versionID == "" {
        // 最新バージョンを取得（シンボリックリンクを辿る）
        linkPath := filepath.Join(fs.dataDir, bucket, key)
        target, _ := os.Readlink(linkPath)
        targetDir = target
        versionID = filepath.Base(target)
    } else {
        // 特定バージョンを取得
        targetDir = fs.versionedObjectPath(bucket, key, versionID)
    }

    // data ファイルを開く
    dataPath := filepath.Join(targetDir, "data")
    file, err := os.Open(dataPath)
    if os.IsNotExist(err) {
        // data がなければ削除マーカー
        return nil, nil, ErrNoSuchKey
    }

    // メタデータ読み込み
    // ...

    return file, &ObjectInfo{VersionID: versionID}, nil
}

func (fs *LocalFS) DeleteObject(bucket, key string, versionID string) error {
    versioningStatus, _ := fs.GetBucketVersioning(bucket)

    if versioningStatus == VersioningEnabled && versionID == "" {
        // 削除マーカー作成
        deleteMarkerID, _ := GenerateVersionID()
        markerDir := fs.versionedObjectPath(bucket, key, deleteMarkerID)

        marker := DeleteMarkerMetadata{
            IsDeleteMarker: true,
            VersionID:      deleteMarkerID,
        }
        // marker を JSON として {markerDir}/.meta に保存
        // シンボリックリンクを削除マーカーディレクトリに更新

        return nil
    } else {
        // 特定バージョンの完全削除（versionID指定時 or バージョニング無効）
        versionDir := fs.versionedObjectPath(bucket, key, versionID)
        return os.RemoveAll(versionDir)
    }
}

func (fs *LocalFS) CompleteMultipartUpload(bucket, key, uploadID string, parts []CompletedPart) (*ObjectInfo, error) {
    // 1. パーツを結合してデータファイル作成
    // 2. バージョニング状態を確認してバージョンID生成（PutObject と同じロジック）
    versioningStatus, _ := fs.GetBucketVersioning(bucket)
    versionID := "null"
    if versioningStatus == VersioningEnabled {
        versionID, _ = GenerateVersionID()
    }

    // 3. .versions/{key}/{versionID}/ にデータとメタデータを保存
    // 4. シンボリックリンク更新

    return &ObjectInfo{
        Key:       key,
        VersionID: versionID,
        // ...
    }, nil
}

// getLatestVersion はシンボリックリンクから最新バージョンを特定
func (fs *LocalFS) getLatestVersion(bucket, key string) (versionID string, isDeleteMarker bool) {
    linkPath := filepath.Join(fs.dataDir, bucket, key)
    target, _ := os.Readlink(linkPath)
    versionID = filepath.Base(target)

    // data ファイルの有無で削除マーカーを判定
    dataPath := filepath.Join(target, "data")
    _, err := os.Stat(dataPath)
    isDeleteMarker = os.IsNotExist(err)

    return versionID, isDeleteMarker
}
```

### 4. S3 API ハンドラーの拡張 (pkg/s3/handler.go)

#### バージョニング設定API
```go
// PUT /{bucket}?versioning
func (h *Handler) handlePutBucketVersioning(w http.ResponseWriter, r *http.Request, bucket string) {
    var config struct {
        XMLName xml.Name `xml:"VersioningConfiguration"`
        Status  string   `xml:"Status"`
    }
    xml.NewDecoder(r.Body).Decode(&config)

    status := storage.VersioningStatus(config.Status)
    h.storage.PutBucketVersioning(bucket, status)
    w.WriteHeader(http.StatusOK)
}

// GET /{bucket}?versioning
func (h *Handler) handleGetBucketVersioning(w http.ResponseWriter, r *http.Request, bucket string) {
    status, _ := h.storage.GetBucketVersioning(bucket)

    config := struct {
        XMLName xml.Name `xml:"VersioningConfiguration"`
        Xmlns   string   `xml:"xmlns,attr"`
        Status  string   `xml:"Status,omitempty"`
    }{
        Xmlns:  "http://s3.amazonaws.com/doc/2006-03-01/",
        Status: string(status),
    }

    w.Header().Set("Content-Type", "application/xml")
    xml.NewEncoder(w).Encode(config)
}
```

#### 既存オブジェクトAPI（バージョニング対応に拡張）
```go
// PUT /{bucket}/{key}
func (h *Handler) handlePutObject(w http.ResponseWriter, r *http.Request, bucket, key string) {
    // 既存実装を拡張
    objInfo, _ := h.storage.PutObject(bucket, key, r.Body, r.ContentLength, r.Header.Get("Content-Type"), metadata)

    // バージョンIDをレスポンスヘッダーに追加
    if objInfo.VersionID != "" && objInfo.VersionID != "null" {
        w.Header().Set("x-amz-version-id", objInfo.VersionID)
    }
    w.WriteHeader(http.StatusOK)
}

// GET /{bucket}/{key}?versionId={versionId}
func (h *Handler) handleGetObject(w http.ResponseWriter, r *http.Request, bucket, key string) {
    // クエリパラメータからversionIdを取得
    versionID := r.URL.Query().Get("versionId")

    reader, objInfo, _ := h.storage.GetObject(bucket, key, versionID)
    defer reader.Close()

    // バージョンIDをレスポンスヘッダーに追加
    if objInfo.VersionID != "" && objInfo.VersionID != "null" {
        w.Header().Set("x-amz-version-id", objInfo.VersionID)
    }

    io.Copy(w, reader)
}

// DELETE /{bucket}/{key}?versionId={versionId}
func (h *Handler) handleDeleteObject(w http.ResponseWriter, r *http.Request, bucket, key string) {
    // クエリパラメータからversionIdを取得
    versionID := r.URL.Query().Get("versionId")

    h.storage.DeleteObject(bucket, key, versionID)

    // 削除マーカーかどうかをヘッダーに追加
    if versionID == "" {
        // バージョニング有効時は削除マーカーが作成される
        w.Header().Set("x-amz-delete-marker", "true")
    }
    w.WriteHeader(http.StatusNoContent)
}

// POST /{bucket}/{key}?uploadId={uploadId}
func (h *Handler) handleCompleteMultipartUpload(w http.ResponseWriter, r *http.Request, bucket, key string) {
    uploadID := r.URL.Query().Get("uploadId")
    // parts を解析...

    objInfo, _ := h.storage.CompleteMultipartUpload(bucket, key, uploadID, parts)

    // バージョンIDをレスポンスに含める
    response := CompleteMultipartUploadResult{
        Bucket:    bucket,
        Key:       key,
        ETag:      objInfo.ETag,
        VersionID: objInfo.VersionID,  // バージョンIDを返す
    }

    w.Header().Set("Content-Type", "application/xml")
    xml.NewEncoder(w).Encode(response)
}
```

#### バージョン一覧API
```go
// GET /{bucket}?versions
func (h *Handler) handleListObjectVersions(w http.ResponseWriter, r *http.Request, bucket string) {
    // クエリパラメータ: prefix, key-marker, version-id-marker, max-keys
    prefix := r.URL.Query().Get("prefix")
    keyMarker := r.URL.Query().Get("key-marker")
    versionIDMarker := r.URL.Query().Get("version-id-marker")
    maxKeys := 1000 // デフォルト

    objects, deleteMarkers, isTruncated, _ := h.storage.ListObjectVersions(bucket, prefix, keyMarker, versionIDMarker, maxKeys)

    // XML レスポンス構築
    // <Version> と <DeleteMarker> を含む ListVersionsResult を返す
}
```

## 受け入れ条件
- [x] PutBucketVersioning API が実装され、バケットのバージョニングを有効化できる
- [x] GetBucketVersioning API が実装され、バージョニング状態を取得できる
- [x] 既存の PutObject API がバージョニング有効時に新しいバージョン ID を生成し、レスポンスヘッダー `x-amz-version-id` で返す
- [x] 既存の GetObject API が `versionId` クエリパラメータで特定バージョンを取得できる
- [x] 既存の DeleteObject API がバージョニング有効時に削除マーカーを作成し、`versionId` 指定時は完全削除する
- [x] CompleteMultipartUpload がバージョニング有効時にバージョン ID を生成し返す
- [x] ListObjectVersions API が実装され、すべてのバージョンと削除マーカーをリストできる
- [x] バージョン ID が一意で予測不可能である（crypto/rand 使用）
- [x] シンボリックリンクによる is_latest 管理が正しく動作する
- [x] ユニットテストが追加され、すべてパスする
- [ ] 統合テストが追加され、AWS SDK からの呼び出しが成功する (将来のタスク)
- [x] 既存のテストがすべてパスする（後方互換性）

## テスト
- [x] ユニットテスト: pkg/storage/localfs_versioning_test.go にバージョニングのテストを追加
- [x] ユニットテスト: pkg/s3/handler_test.go にバージョニング API のテストを追加
  - TestPutBucketVersioning
  - TestGetBucketVersioning
  - TestPutObjectWithVersioning
  - TestGetObjectWithVersioning
  - TestDeleteObjectWithVersioning
  - TestListObjectVersions
- [ ] 統合テスト: pkg/integration/integration_test.go にバージョニング特化のテストを追加 (将来のタスク)

### テストケース（実装状況）
1. **バージョニング設定** ✅
   - バージョニング有効化・停止・状態取得
   - TestPutGetBucketVersioning, TestPutBucketVersioning, TestGetBucketVersioning
2. **PutObject の拡張** ✅
   - バージョニング無効時: null バージョンで上書き（TestVersioningNonVersionedBucket）
   - バージョニング有効時: 新バージョン生成、複数バージョン保持（TestPutObjectWithVersioning）
   - レスポンスヘッダー `x-amz-version-id` の検証（TestPutObjectWithVersioning）
3. **GetObject の拡張** ✅
   - `versionId` なし: 最新バージョン取得（TestGetObjectWithVersioning）
   - `versionId` 指定: 特定バージョン取得（TestGetObjectWithVersioning）
   - 削除マーカーが最新の場合: 404 エラー（TestDeleteObjectCreateDeleteMarker）
4. **DeleteObject の拡張** ✅
   - `versionId` なし、バージョニング有効: 削除マーカー作成（TestDeleteObjectCreateDeleteMarker, TestDeleteObjectWithVersioning）
   - `versionId` 指定: 特定バージョンの完全削除（TestDeleteObjectSpecificVersion, TestDeleteObjectWithVersioning）
   - 削除マーカーの削除: オブジェクト復活（実装済み、明示的テストは今後追加可能）
5. **Multipart Upload** ✅
   - CompleteMultipartUpload がバージョンIDを返す（TestCompleteMultipartUploadVersioning）
   - バージョニング有効時に新バージョン生成（TestCompleteMultipartUploadVersioning）
6. **ListObjectVersions** ✅
   - 全バージョンと削除マーカーの一覧取得（TestListObjectVersions）
   - IsLatest フラグの正確性（TestListObjectVersions）
   - ページネーション（TestListObjectVersionsPagination, TestListObjectVersions）
7. **同時実行** ⏳
   - 複数の PutObject 同時実行時の整合性（シンボリックリンクのアトミック性により保証、明示的な並行テストは今後追加可能）

## 補足

### ストレージレイアウト
```
data/
└── bucket/
    ├── .versioning          # バージョニング設定（"Enabled" or "Suspended"）
    ├── object1.txt -> .versions/object1.txt/{latest-version-id}/  # ディレクトリを指す
    └── .versions/
        └── object1.txt/
            ├── {version-id-1}/
            │   ├── data                # 実データ
            │   └── .meta               # VersionMetadata (JSON)
            ├── {version-id-2}/
            │   ├── data
            │   └── .meta
            └── {delete-marker-id}/
                └── .meta               # DeleteMarkerMetadata (JSON) ※dataファイルなし
```

#### メタデータファイルの形式

**通常のバージョン (VersionMetadata)**:
```json
{
  "content_type": "text/plain",
  "etag": "\"d41d8cd98f00b204e9800998ecf8427e\"",
  "metadata": {"custom-key": "value"},
  "version_id": "abc123def456"
}
```

**削除マーカー (DeleteMarkerMetadata)**:
```json
{
  "is_delete_marker": true,
  "version_id": "dm789xyz"
}
```

削除マーカーは `.meta` ファイルのみで構成され、`data` ファイルは存在しません。

#### IsLatest の判定方法

- **最新バージョンの特定**: シンボリックリンク `{bucket}/{key}` が指すディレクトリが最新バージョン
- **削除マーカーの判定**: 最新バージョンディレクトリに `data` ファイルが存在しなければ削除マーカー
- **同時リクエスト対応**: シンボリックリンクの更新はアトミックなため、`is_latest` フィールドの競合問題を回避

### パフォーマンスの考慮
- バージョン数が増えると、ListObjectVersions が遅くなる可能性
- 将来的には、古いバージョンのアーカイブや削除ポリシーを検討

### セキュリティの考慮
- バージョン ID は予測不可能である必要がある（crypto/rand を使用）
- 削除マーカーも通常のバージョンと同様に検証が必要

### 同時実行制御
- **is_latest の管理**: メタデータファイルに永続化せず、シンボリックリンクで管理
- **アトミック性**: `os.Symlink()` によるシンボリックリンク更新は単一操作で完結
- **競合回避**: 複数の PutObject が同時実行されても、最後の `os.Symlink()` が勝つ
- **一貫性**: 各バージョンは独立したディレクトリに保存されるため、データの整合性を保証

## ステータス
Status: Completed (Core Implementation)

### 実装完了内容
- ✅ コア機能の完全実装
  - PutBucketVersioning / GetBucketVersioning API
  - PutObject のバージョニング対応（バージョンID生成・返却）
  - GetObject のバージョニング対応（versionId パラメータ）
  - DeleteObject のバージョニング対応（削除マーカー・特定バージョン削除）
  - CompleteMultipartUpload のバージョニング対応
  - ListObjectVersions API（ページネーション・IsLatest計算含む）
- ✅ シンボリックリンクによる最新バージョン管理
- ✅ バージョンID生成（crypto/rand による128ビットランダムID）
- ✅ 包括的なユニットテスト
  - ストレージ層: 8つのテストケース（全てパス）
  - S3ハンドラー層: 6つのバージョニング関連テスト（全てパス）
- ✅ 後方互換性の確認（既存テスト全てパス）

### 将来のタスク
- AWS SDK を使ったバージョニング特化の統合テスト
- MFA Delete、オブジェクトロック、レプリケーションなどの拡張機能
