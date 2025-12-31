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
    VersionID    string
    IsLatest     bool
    IsDeleteMarker bool
}

// ObjectInfo に追加
type ObjectInfo struct {
    // 既存のフィールド...
    VersionID    string
    IsLatest     bool
}

// Storage interface に追加
type Storage interface {
    // 既存のメソッド...

    // Versioning operations
    PutBucketVersioning(bucket string, status VersioningStatus) error
    GetBucketVersioning(bucket string) (VersioningStatus, error)

    // Versioned object operations
    PutObjectVersioned(bucket, key string, reader io.Reader, size int64, contentType string, metadata map[string]string) (*ObjectInfo, error)
    GetObjectVersion(bucket, key, versionID string) (io.ReadCloser, *ObjectInfo, error)
    DeleteObjectVersion(bucket, key, versionID string) (*VersionInfo, error)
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

```go
// バージョニング設定の保存パス
func (fs *LocalFS) versioningConfigPath(bucket string) string {
    return filepath.Join(fs.dataDir, bucket, ".versioning")
}

// バージョン付きオブジェクトのパス
func (fs *LocalFS) versionedObjectPath(bucket, key, versionID string) string {
    return filepath.Join(fs.dataDir, bucket, ".versions", key, versionID)
}

func (fs *LocalFS) PutBucketVersioning(bucket string, status VersioningStatus) error {
    if err := fs.validateBucketName(bucket); err != nil {
        return err
    }

    bucketPath := filepath.Join(fs.dataDir, bucket)
    if _, err := os.Stat(bucketPath); os.IsNotExist(err) {
        return ErrNoSuchBucket
    }

    // バージョニング設定を保存
    configPath := fs.versioningConfigPath(bucket)
    data := []byte(status)
    return os.WriteFile(configPath, data, 0600)
}

func (fs *LocalFS) GetBucketVersioning(bucket string) (VersioningStatus, error) {
    if err := fs.validateBucketName(bucket); err != nil {
        return VersioningUnversioned, err
    }

    configPath := fs.versioningConfigPath(bucket)
    data, err := os.ReadFile(configPath)
    if os.IsNotExist(err) {
        return VersioningUnversioned, nil
    }
    if err != nil {
        return VersioningUnversioned, err
    }

    return VersioningStatus(data), nil
}

func (fs *LocalFS) PutObjectVersioned(bucket, key string, reader io.Reader, size int64, contentType string, metadata map[string]string) (*ObjectInfo, error) {
    // バージョニング状態を確認
    versioningStatus, err := fs.GetBucketVersioning(bucket)
    if err != nil {
        return nil, err
    }

    var versionID string
    if versioningStatus == VersioningEnabled {
        // 新しいバージョン ID を生成
        versionID, err = GenerateVersionID()
        if err != nil {
            return nil, err
        }
    } else {
        // バージョニング無効または停止中は "null"
        versionID = "null"
    }

    // バージョン付きオブジェクトを保存
    versionPath := fs.versionedObjectPath(bucket, key, versionID)
    versionDir := filepath.Dir(versionPath)
    if err := os.MkdirAll(versionDir, 0700); err != nil {
        return nil, err
    }

    // ファイルに書き込み
    tempPath := versionPath + ".tmp"
    tempFile, err := os.OpenFile(tempPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
    if err != nil {
        return nil, err
    }
    defer os.Remove(tempPath)

    hash := md5.New()
    writer := io.MultiWriter(tempFile, hash)

    if _, err := io.Copy(writer, reader); err != nil {
        tempFile.Close()
        return nil, err
    }
    tempFile.Close()

    etag := fmt.Sprintf("\"%x\"", hash.Sum(nil))

    // メタデータを保存
    metaData := struct {
        ContentType string            `json:"content_type"`
        ETag        string            `json:"etag"`
        Metadata    map[string]string `json:"metadata,omitempty"`
        VersionID   string            `json:"version_id"`
        IsLatest    bool              `json:"is_latest"`
    }{
        ContentType: contentType,
        ETag:        etag,
        Metadata:    metadata,
        VersionID:   versionID,
        IsLatest:    true,
    }

    metaJSON, _ := json.Marshal(metaData)
    os.WriteFile(versionPath+".meta", metaJSON, 0600)

    // アトミックに rename
    if err := os.Rename(tempPath, versionPath); err != nil {
        return nil, err
    }

    // 現在のバージョンへのシンボリックリンクを更新
    currentPath := filepath.Join(fs.dataDir, bucket, key)
    currentDir := filepath.Dir(currentPath)
    os.MkdirAll(currentDir, 0700)

    os.Remove(currentPath) // 古いリンクを削除
    os.Symlink(versionPath, currentPath)

    stat, _ := os.Stat(versionPath)
    return &ObjectInfo{
        Key:          key,
        Size:         stat.Size(),
        LastModified: stat.ModTime(),
        ETag:         etag,
        ContentType:  contentType,
        VersionID:    versionID,
        IsLatest:     true,
    }, nil
}

func (fs *LocalFS) DeleteObjectVersion(bucket, key, versionID string) (*VersionInfo, error) {
    versioningStatus, _ := fs.GetBucketVersioning(bucket)

    if versioningStatus == VersioningEnabled {
        // バージョニング有効: 削除マーカーを作成
        if versionID == "" {
            // 最新バージョンに対する削除
            deleteMarkerID, _ := GenerateVersionID()

            // 削除マーカーを保存
            markerPath := fs.versionedObjectPath(bucket, key, deleteMarkerID)
            markerDir := filepath.Dir(markerPath)
            os.MkdirAll(markerDir, 0700)

            metaData := struct {
                IsDeleteMarker bool   `json:"is_delete_marker"`
                VersionID      string `json:"version_id"`
                IsLatest       bool   `json:"is_latest"`
            }{
                IsDeleteMarker: true,
                VersionID:      deleteMarkerID,
                IsLatest:       true,
            }

            metaJSON, _ := json.Marshal(metaData)
            os.WriteFile(markerPath+".meta", metaJSON, 0600)

            return &VersionInfo{
                VersionID:      deleteMarkerID,
                IsDeleteMarker: true,
            }, nil
        } else {
            // 特定バージョンの完全削除
            versionPath := fs.versionedObjectPath(bucket, key, versionID)
            os.Remove(versionPath)
            os.Remove(versionPath + ".meta")

            return &VersionInfo{
                VersionID:      versionID,
                IsDeleteMarker: false,
            }, nil
        }
    } else {
        // バージョニング無効: 完全削除
        objectPath := filepath.Join(fs.dataDir, bucket, key)
        os.Remove(objectPath)
        os.Remove(objectPath + ".meta")

        return &VersionInfo{
            VersionID:      "null",
            IsDeleteMarker: false,
        }, nil
    }
}
```

### 4. S3 API ハンドラーの追加 (pkg/s3/handler.go)

```go
// handlePutBucketVersioning handles PUT /{bucket}?versioning
func (h *Handler) handlePutBucketVersioning(w http.ResponseWriter, r *http.Request, bucket string) {
    var config struct {
        XMLName xml.Name `xml:"VersioningConfiguration"`
        Status  string   `xml:"Status"`
    }

    if err := xml.NewDecoder(r.Body).Decode(&config); err != nil {
        WriteErrorResponse(w, ErrCodeMalformedXML, "/"+bucket)
        return
    }

    status := storage.VersioningStatus(config.Status)
    if status != storage.VersioningEnabled && status != storage.VersioningSuspended {
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket)
        return
    }

    if err := h.storage.PutBucketVersioning(bucket, status); err != nil {
        errCode := ConvertStorageError(err)
        WriteErrorResponse(w, errCode, "/"+bucket)
        return
    }

    w.WriteHeader(http.StatusOK)
}

// handleGetBucketVersioning handles GET /{bucket}?versioning
func (h *Handler) handleGetBucketVersioning(w http.ResponseWriter, r *http.Request, bucket string) {
    status, err := h.storage.GetBucketVersioning(bucket)
    if err != nil {
        errCode := ConvertStorageError(err)
        WriteErrorResponse(w, errCode, "/"+bucket)
        return
    }

    config := struct {
        XMLName xml.Name `xml:"VersioningConfiguration"`
        Xmlns   string   `xml:"xmlns,attr"`
        Status  string   `xml:"Status,omitempty"`
    }{
        Xmlns:  "http://s3.amazonaws.com/doc/2006-03-01/",
        Status: string(status),
    }

    w.Header().Set("Content-Type", "application/xml")
    w.WriteHeader(http.StatusOK)
    xml.NewEncoder(w).Encode(config)
}
```

## 受け入れ条件
- [ ] PutBucketVersioning API が実装され、バケットのバージョニングを有効化できる
- [ ] GetBucketVersioning API が実装され、バージョニング状態を取得できる
- [ ] バージョニング有効時、PutObject が新しいバージョン ID を生成する
- [ ] バージョニング有効時、DeleteObject が削除マーカーを作成する
- [ ] GetObject でバージョン ID を指定して特定バージョンを取得できる
- [ ] ListObjectVersions API が実装され、すべてのバージョンをリストできる
- [ ] バージョン ID が一意で予測不可能である
- [ ] ユニットテストが追加され、すべてパスする
- [ ] 統合テストが追加され、AWS SDK からの呼び出しが成功する
- [ ] 既存のテストがすべてパスする

## テスト
- [ ] ユニットテスト: pkg/storage/localfs_test.go にバージョニングのテストを追加
- [ ] ユニットテスト: pkg/s3/handler_test.go にバージョニング API のテストを追加
- [ ] 統合テスト: pkg/integration/integration_test.go にバージョニングのテストを追加

### テストケース
1. バージョニング有効化
2. バージョニング停止
3. バージョニング有効時のオブジェクト上書き
4. バージョニング有効時のオブジェクト削除（削除マーカー）
5. 特定バージョンの取得
6. 特定バージョンの完全削除
7. ListObjectVersions でのバージョン一覧取得

## 補足

### ストレージレイアウト
```
data/
└── bucket/
    ├── .versioning          # バージョニング設定
    ├── object1.txt -> .versions/object1.txt/{latest-version-id}
    └── .versions/
        └── object1.txt/
            ├── version-id-1/
            │   ├── data
            │   └── .meta
            ├── version-id-2/
            │   ├── data
            │   └── .meta
            └── delete-marker-id/
                └── .meta    # 削除マーカー
```

### パフォーマンスの考慮
- バージョン数が増えると、ListObjectVersions が遅くなる可能性
- 将来的には、古いバージョンのアーカイブや削除ポリシーを検討

### セキュリティの考慮
- バージョン ID は予測不可能である必要がある（crypto/rand を使用）
- 削除マーカーも通常のバージョンと同様に検証が必要

## ステータス
Status: TODO
