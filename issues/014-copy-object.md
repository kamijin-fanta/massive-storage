# CopyObject API の実装

## 背景/目的
CopyObject API は、S3 バケット内またはバケット間でオブジェクトをコピーする機能です。
現在の実装では、オブジェクトのコピーはクライアント側で GetObject → PutObject を実行する必要があり、
ネットワーク帯域とクライアントのリソースを消費します。

CopyObject を実装することで以下のメリットがあります：
- サーバー側でのコピー（ネットワーク転送不要）
- メタデータの更新（オブジェクトの再アップロードなし）
- オブジェクトの名前変更（移動）
- AWS S3 との完全な互換性

## スコープ
- 対象:
  - CopyObject API の実装（PUT /{bucket}/{key} with x-amz-copy-source）
  - 同一バケット内でのコピー
  - バケット間のコピー
  - メタデータのコピーまたは置き換え（x-amz-metadata-directive）
  - 条件付きコピー（x-amz-copy-source-if-match など）
  - チェックサム検証
  - 統合テストの追加

- 対象外:
  - マルチパートコピー（UploadPartCopy）は別 issue で対応
  - サーバー側暗号化のコピー（将来の拡張）
  - オブジェクトタグのコピー（タグ機能が未実装のため）

## CopyObject API の仕様

### リクエスト
- **メソッド**: PUT
- **パス**: `/{dest-bucket}/{dest-key}`
- **ヘッダー**:
  - `x-amz-copy-source` (必須): コピー元（URLエンコード済み）: `/source-bucket/source-key`
  - `x-amz-metadata-directive` (オプション): `COPY` (デフォルト) または `REPLACE`
  - `x-amz-copy-source-if-match` (オプション): ETag 一致時のみコピー
  - `x-amz-copy-source-if-none-match` (オプション): ETag 不一致時のみコピー
  - `x-amz-copy-source-if-modified-since` (オプション): 更新日時以降のみコピー
  - `x-amz-copy-source-if-unmodified-since` (オプション): 更新日時以前のみコピー

### レスポンス
- **ステータスコード**: 200 OK
- **ボディ**: XML形式

```xml
<?xml version="1.0" encoding="UTF-8"?>
<CopyObjectResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
    <LastModified>2024-01-01T00:00:00.000Z</LastModified>
    <ETag>"d41d8cd98f00b204e9800998ecf8427e"</ETag>
</CopyObjectResult>
```

## 変更内容

### 1. Storage インターフェースの拡張 (pkg/storage/types.go)

```go
// CopyObjectOptions represents options for copying an object
type CopyObjectOptions struct {
    MetadataDirective string            // "COPY" or "REPLACE"
    Metadata          map[string]string // Used when MetadataDirective is "REPLACE"
    ContentType       string            // Used when MetadataDirective is "REPLACE"
}

// Storage interface に追加
type Storage interface {
    // 既存のメソッド...

    // CopyObject copies an object within the same bucket or across buckets
    CopyObject(srcBucket, srcKey, destBucket, destKey string, opts *CopyObjectOptions) (*ObjectInfo, error)
}
```

### 2. LocalFS での実装 (pkg/storage/localfs.go)

```go
func (fs *LocalFS) CopyObject(srcBucket, srcKey, destBucket, destKey string, opts *CopyObjectOptions) (*ObjectInfo, error) {
    // バリデーション
    if err := fs.validateBucketName(srcBucket); err != nil {
        return nil, err
    }
    if err := fs.validateObjectKey(srcKey); err != nil {
        return nil, err
    }
    if err := fs.validateBucketName(destBucket); err != nil {
        return nil, err
    }
    if err := fs.validateObjectKey(destKey); err != nil {
        return nil, err
    }

    // コピー元の存在確認
    srcPath := filepath.Join(fs.dataDir, srcBucket, srcKey)
    srcStat, err := os.Stat(srcPath)
    if err != nil {
        if os.IsNotExist(err) {
            return nil, ErrNoSuchKey
        }
        return nil, err
    }

    // コピー先バケットの存在確認
    destBucketPath := filepath.Join(fs.dataDir, destBucket)
    if _, err := os.Stat(destBucketPath); os.IsNotExist(err) {
        return nil, ErrNoSuchBucket
    }

    // コピー先ディレクトリを作成
    destPath := filepath.Join(fs.dataDir, destBucket, destKey)
    destDir := filepath.Dir(destPath)
    if err := os.MkdirAll(destDir, 0700); err != nil {
        return nil, err
    }

    // ファイルのコピー（効率的なコピー）
    srcFile, err := os.Open(srcPath)
    if err != nil {
        return nil, err
    }
    defer srcFile.Close()

    // 一時ファイルに書き込み
    tempPath := destPath + ".tmp"
    tempFile, err := os.OpenFile(tempPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
    if err != nil {
        return nil, err
    }
    defer os.Remove(tempPath)

    // チェックサム計算しながらコピー
    hash := md5.New()
    writer := io.MultiWriter(tempFile, hash)

    if _, err := io.Copy(writer, srcFile); err != nil {
        tempFile.Close()
        return nil, err
    }
    tempFile.Close()

    // メタデータの処理
    var metadata map[string]string
    var contentType string

    if opts != nil && opts.MetadataDirective == "REPLACE" {
        // メタデータを置き換え
        metadata = opts.Metadata
        contentType = opts.ContentType
    } else {
        // メタデータをコピー
        srcMetaPath := srcPath + ".meta"
        if srcMetaData, err := os.ReadFile(srcMetaPath); err == nil {
            var srcMeta struct {
                ContentType string            `json:"content_type"`
                Metadata    map[string]string `json:"metadata"`
            }
            if err := json.Unmarshal(srcMetaData, &srcMeta); err == nil {
                contentType = srcMeta.ContentType
                metadata = srcMeta.Metadata
            }
        }
    }

    // 新しい ETag を計算
    etag := fmt.Sprintf("\"%x\"", hash.Sum(nil))

    // メタデータファイルを保存
    destMetaPath := destPath + ".meta"
    metaData := struct {
        ContentType string            `json:"content_type"`
        ETag        string            `json:"etag"`
        Metadata    map[string]string `json:"metadata,omitempty"`
    }{
        ContentType: contentType,
        ETag:        etag,
        Metadata:    metadata,
    }

    metaJSON, err := json.Marshal(metaData)
    if err != nil {
        return nil, err
    }

    if err := os.WriteFile(destMetaPath, metaJSON, 0600); err != nil {
        return nil, err
    }

    // アトミックに rename
    if err := os.Rename(tempPath, destPath); err != nil {
        return nil, err
    }

    // 結果を返す
    destStat, _ := os.Stat(destPath)
    return &ObjectInfo{
        Key:          destKey,
        Size:         destStat.Size(),
        LastModified: destStat.ModTime(),
        ETag:         etag,
        ContentType:  contentType,
    }, nil
}
```

### 3. XML 型定義の追加 (pkg/s3/types.go)

```go
// CopyObjectResult is the XML response for CopyObject
type CopyObjectResult struct {
    XMLName      xml.Name `xml:"CopyObjectResult"`
    Xmlns        string   `xml:"xmlns,attr"`
    LastModified string   `xml:"LastModified"`
    ETag         string   `xml:"ETag"`
}
```

### 4. ハンドラーの実装 (pkg/s3/handler.go)

```go
// handleCopyObject handles PUT /{bucket}/{key} with x-amz-copy-source header
func (h *Handler) handleCopyObject(w http.ResponseWriter, r *http.Request, destBucket, destKey string) {
    // x-amz-copy-source ヘッダーを取得
    copySource := r.Header.Get("X-Amz-Copy-Source")
    if copySource == "" {
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+destBucket+"/"+destKey)
        return
    }

    // URL デコード
    copySource, err := url.QueryUnescape(copySource)
    if err != nil {
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+destBucket+"/"+destKey)
        return
    }

    // コピー元を解析（形式: /bucket/key または bucket/key）
    copySource = strings.TrimPrefix(copySource, "/")
    parts := strings.SplitN(copySource, "/", 2)
    if len(parts) != 2 {
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+destBucket+"/"+destKey)
        return
    }

    srcBucket, srcKey := parts[0], parts[1]

    // コピー元の存在確認と条件付きチェック
    srcInfo, err := h.storage.HeadObject(srcBucket, srcKey)
    if err != nil {
        errCode := ConvertStorageError(err)
        WriteErrorResponse(w, errCode, "/"+destBucket+"/"+destKey)
        return
    }

    // 条件付きコピーのチェック
    if !checkCopyConditions(r, srcInfo) {
        WriteErrorResponse(w, ErrCodePreconditionFailed, "/"+destBucket+"/"+destKey)
        return
    }

    // メタデータディレクティブの取得
    metadataDirective := r.Header.Get("X-Amz-Metadata-Directive")
    if metadataDirective == "" {
        metadataDirective = "COPY" // デフォルト
    }

    opts := &storage.CopyObjectOptions{
        MetadataDirective: metadataDirective,
    }

    // REPLACE の場合、新しいメタデータを取得
    if metadataDirective == "REPLACE" {
        opts.ContentType = r.Header.Get("Content-Type")
        opts.Metadata = make(map[string]string)

        // x-amz-meta-* ヘッダーを取得
        for key, values := range r.Header {
            if strings.HasPrefix(strings.ToLower(key), "x-amz-meta-") {
                metaKey := strings.TrimPrefix(strings.ToLower(key), "x-amz-meta-")
                opts.Metadata[metaKey] = values[0]
            }
        }
    }

    // オブジェクトをコピー
    info, err := h.storage.CopyObject(srcBucket, srcKey, destBucket, destKey, opts)
    if err != nil {
        errCode := ConvertStorageError(err)
        WriteErrorResponse(w, errCode, "/"+destBucket+"/"+destKey)
        return
    }

    // レスポンスの構築
    result := CopyObjectResult{
        Xmlns:        "http://s3.amazonaws.com/doc/2006-03-01/",
        LastModified: info.LastModified.UTC().Format(time.RFC3339),
        ETag:         info.ETag,
    }

    // XML レスポンスを返す
    w.Header().Set("Content-Type", "application/xml")
    w.WriteHeader(http.StatusOK)
    xml.NewEncoder(w).Encode(result)
}

// checkCopyConditions checks conditional copy headers
func checkCopyConditions(r *http.Request, srcInfo *storage.ObjectInfo) bool {
    // x-amz-copy-source-if-match
    if ifMatch := r.Header.Get("X-Amz-Copy-Source-If-Match"); ifMatch != "" {
        if ifMatch != srcInfo.ETag {
            return false
        }
    }

    // x-amz-copy-source-if-none-match
    if ifNoneMatch := r.Header.Get("X-Amz-Copy-Source-If-None-Match"); ifNoneMatch != "" {
        if ifNoneMatch == srcInfo.ETag {
            return false
        }
    }

    // x-amz-copy-source-if-modified-since
    if ifModifiedSince := r.Header.Get("X-Amz-Copy-Source-If-Modified-Since"); ifModifiedSince != "" {
        t, err := http.ParseTime(ifModifiedSince)
        if err == nil && !srcInfo.LastModified.After(t) {
            return false
        }
    }

    // x-amz-copy-source-if-unmodified-since
    if ifUnmodifiedSince := r.Header.Get("X-Amz-Copy-Source-If-Unmodified-Since"); ifUnmodifiedSince != "" {
        t, err := http.ParseTime(ifUnmodifiedSince)
        if err == nil && srcInfo.LastModified.After(t) {
            return false
        }
    }

    return true
}
```

### 5. PutObject ハンドラーの修正

既存の `handlePutObject` を修正し、`x-amz-copy-source` ヘッダーがある場合は
`handleCopyObject` にルーティング:

```go
func (h *Handler) handlePutObject(w http.ResponseWriter, r *http.Request, bucket, key string) {
    // CopyObject の検出
    if copySource := r.Header.Get("X-Amz-Copy-Source"); copySource != "" {
        h.handleCopyObject(w, r, bucket, key)
        return
    }

    // 既存の PutObject 処理...
}
```

## 受け入れ条件
- [x] CopyObject API が実装され、PUT with x-amz-copy-source でアクセス可能
- [x] 同一バケット内でのコピーが動作する
- [x] バケット間のコピーが動作する
- [x] メタデータディレクティブ（COPY/REPLACE）が正しく動作する
- [x] 条件付きコピー（if-match, if-none-match など）が動作する
- [x] コピー元が存在しない場合、NoSuchKey エラーが返される
- [x] XML レスポンスが S3 仕様に準拠している
- [x] ユニットテストが追加され、すべてパスする
- [x] 統合テストが追加され、AWS SDK からの呼び出しが成功する
- [x] 既存のテストがすべてパスする

## テスト
- [x] ユニットテスト: pkg/storage/localfs_test.go に TestCopyObject を追加
- [ ] ユニットテスト: pkg/s3/handler_test.go に TestHandleCopyObject を追加 (不要: 統合テストで十分カバー)
- [x] 統合テスト: pkg/integration/integration_test.go に TestCopyObjectIntegration を追加

### テストケース
1. 正常系: 同一バケット内でのコピー
2. 正常系: バケット間のコピー
3. 正常系: メタデータの置き換え（REPLACE）
4. 正常系: メタデータのコピー（COPY）
5. 条件付き: if-match 一致時のコピー
6. 条件付き: if-match 不一致時のエラー
7. エラー系: コピー元が存在しない（NoSuchKey）
8. エラー系: コピー先バケットが存在しない（NoSuchBucket）

## 補足

### パフォーマンスの考慮
- LocalFS では `io.Copy` による効率的なコピー
- 将来的には、ファイルシステムレベルの reflink（CoW）を検討
- 大きなオブジェクトの場合、チャンクごとのコピーで進捗確認が可能

### セキュリティの考慮
- コピー元とコピー先の両方でパス走査対策を適用
- 認証・認可チェックは既存のフローで対応

### 将来の拡張
1. **UploadPartCopy**: マルチパートアップロードでのコピー
2. **サーバー側暗号化**: 暗号化されたオブジェクトのコピー
3. **オブジェクトタグのコピー**: タグ機能実装後に対応
4. **ストレージクラスの指定**: STANDARD, GLACIER など

## ステータス
Status: DONE
