# ListParts API の実装

## 背景/目的
ListParts API は、マルチパートアップロードで既にアップロードされたパーツのリストを取得するための API です。
現在、InitiateMultipartUpload、UploadPart、CompleteMultipartUpload、AbortMultipartUpload は実装されていますが、ListParts は NotImplemented を返しています（pkg/s3/handler.go:981-991）。

マルチパートアップロードの完全なサポートには、この API の実装が不可欠です。特に以下のユースケースで必要となります：
- アップロード中断後の再開時に、どのパーツがアップロード済みかを確認
- アップロードの進捗確認
- クライアント側でのパート検証

## スコープ
- 対象:
  - ListParts API の実装（GET /{bucket}/{key}?uploadId={uploadId}）
  - ページネーション対応（part-number-marker, max-parts）
  - XML レスポンスの生成
  - ストレージレイヤーでのパート情報取得機能の追加
  - 統合テストの追加

- 対象外:
  - パートのコピー機能（UploadPartCopy）は別 issue で対応

## ListParts API の仕様

### リクエスト
- **メソッド**: GET
- **パス**: `/{bucket}/{key}?uploadId={uploadId}`
- **クエリパラメータ**:
  - `uploadId` (必須): マルチパートアップロードID
  - `max-parts` (オプション): 返すパートの最大数（デフォルト: 1000、最大: 1000）
  - `part-number-marker` (オプション): リストの開始位置（この番号より大きいパート番号から返す）

### レスポンス
- **ステータスコード**: 200 OK
- **ボディ**: XML形式

```xml
<?xml version="1.0" encoding="UTF-8"?>
<ListPartsResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
    <Bucket>bucket-name</Bucket>
    <Key>object-key</Key>
    <UploadId>upload-id</UploadId>
    <Initiator>
        <ID>initiator-id</ID>
        <DisplayName>initiator-display-name</DisplayName>
    </Initiator>
    <Owner>
        <ID>owner-id</ID>
        <DisplayName>owner-display-name</DisplayName>
    </Owner>
    <StorageClass>STANDARD</StorageClass>
    <PartNumberMarker>0</PartNumberMarker>
    <NextPartNumberMarker>2</NextPartNumberMarker>
    <MaxParts>1000</MaxParts>
    <IsTruncated>false</IsTruncated>
    <Part>
        <PartNumber>1</PartNumber>
        <LastModified>2024-01-01T00:00:00.000Z</LastModified>
        <ETag>"etag-value"</ETag>
        <Size>5242880</Size>
    </Part>
    <Part>
        <PartNumber>2</PartNumber>
        <LastModified>2024-01-01T00:01:00.000Z</LastModified>
        <ETag>"etag-value-2"</ETag>
        <Size>5242880</Size>
    </Part>
</ListPartsResult>
```

## 変更内容

### 1. Storage インターフェースの拡張 (pkg/storage/types.go)

```go
// PartInfo represents information about an uploaded part
type PartInfo struct {
    PartNumber   int
    Size         int64
    ETag         string
    LastModified time.Time
}

// Storage interface に追加
type Storage interface {
    // 既存のメソッド...

    // ListParts lists uploaded parts for a multipart upload
    ListParts(bucket, key, uploadID string, partNumberMarker int, maxParts int) ([]PartInfo, bool, error)
}
```

### 2. LocalFS での実装 (pkg/storage/localfs.go)

```go
func (fs *LocalFS) ListParts(bucket, key, uploadID string, partNumberMarker int, maxParts int) ([]PartInfo, bool, error) {
    // Validate inputs
    if err := fs.validateBucketName(bucket); err != nil {
        return nil, false, err
    }
    if err := fs.validateObjectKey(key); err != nil {
        return nil, false, err
    }

    // マルチパートディレクトリのパスを取得
    uploadDir := filepath.Join(fs.dataDir, bucket, ".multipart", uploadID)

    // ディレクトリの存在確認
    if _, err := os.Stat(uploadDir); os.IsNotExist(err) {
        return nil, false, ErrNoSuchUpload
    }

    // パートファイルの一覧取得
    entries, err := os.ReadDir(uploadDir)
    if err != nil {
        return nil, false, err
    }

    var parts []PartInfo
    for _, entry := range entries {
        if entry.IsDir() {
            continue
        }

        // パート番号を抽出（ファイル名形式: part-{number}.dat）
        var partNum int
        if _, err := fmt.Sscanf(entry.Name(), "part-%d.dat", &partNum); err != nil {
            continue
        }

        // partNumberMarker より大きいパート番号のみ
        if partNum <= partNumberMarker {
            continue
        }

        // ファイル情報取得
        info, err := entry.Info()
        if err != nil {
            continue
        }

        // メタデータファイルから ETag を読み込む
        metaPath := filepath.Join(uploadDir, fmt.Sprintf("part-%d.meta", partNum))
        metaData, err := os.ReadFile(metaPath)
        if err != nil {
            continue
        }

        var meta struct {
            ETag string `json:"etag"`
        }
        if err := json.Unmarshal(metaData, &meta); err != nil {
            continue
        }

        parts = append(parts, PartInfo{
            PartNumber:   partNum,
            Size:         info.Size(),
            ETag:         meta.ETag,
            LastModified: info.ModTime(),
        })
    }

    // パート番号でソート
    sort.Slice(parts, func(i, j int) bool {
        return parts[i].PartNumber < parts[j].PartNumber
    })

    // ページネーション処理
    isTruncated := false
    if len(parts) > maxParts {
        parts = parts[:maxParts]
        isTruncated = true
    }

    return parts, isTruncated, nil
}
```

### 3. XML 型定義の追加 (pkg/s3/types.go)

```go
// ListPartsResult is the XML response for ListParts
type ListPartsResult struct {
    XMLName              xml.Name `xml:"ListPartsResult"`
    Xmlns                string   `xml:"xmlns,attr"`
    Bucket               string   `xml:"Bucket"`
    Key                  string   `xml:"Key"`
    UploadId             string   `xml:"UploadId"`
    Initiator            Owner    `xml:"Initiator"`
    Owner                Owner    `xml:"Owner"`
    StorageClass         string   `xml:"StorageClass"`
    PartNumberMarker     int      `xml:"PartNumberMarker"`
    NextPartNumberMarker int      `xml:"NextPartNumberMarker"`
    MaxParts             int      `xml:"MaxParts"`
    IsTruncated          bool     `xml:"IsTruncated"`
    Parts                []Part   `xml:"Part"`
}

// Part represents a part in ListParts response
type Part struct {
    PartNumber   int    `xml:"PartNumber"`
    LastModified string `xml:"LastModified"`
    ETag         string `xml:"ETag"`
    Size         int64  `xml:"Size"`
}
```

### 4. ハンドラーの実装 (pkg/s3/handler.go)

```go
// handleListParts handles GET /{bucket}/{key}?uploadId={uploadId}
func (h *Handler) handleListParts(w http.ResponseWriter, r *http.Request, bucket, key string) {
    query := r.URL.Query()

    // uploadId は必須
    uploadID := query.Get("uploadId")
    if uploadID == "" {
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
        return
    }

    // max-parts のパース（デフォルト: 1000）
    maxParts := 1000
    if maxPartsStr := query.Get("max-parts"); maxPartsStr != "" {
        if parsed, err := strconv.Atoi(maxPartsStr); err == nil && parsed > 0 {
            maxParts = parsed
            if maxParts > 1000 {
                maxParts = 1000
            }
        }
    }

    // part-number-marker のパース（デフォルト: 0）
    partNumberMarker := 0
    if markerStr := query.Get("part-number-marker"); markerStr != "" {
        if parsed, err := strconv.Atoi(markerStr); err == nil && parsed >= 0 {
            partNumberMarker = parsed
        }
    }

    // ストレージからパート情報を取得
    parts, isTruncated, err := h.storage.ListParts(bucket, key, uploadID, partNumberMarker, maxParts)
    if err != nil {
        errCode := ConvertStorageError(err)
        WriteErrorResponse(w, errCode, "/"+bucket+"/"+key)
        return
    }

    // レスポンスの構築
    result := ListPartsResult{
        Xmlns:            "http://s3.amazonaws.com/doc/2006-03-01/",
        Bucket:           bucket,
        Key:              key,
        UploadId:         uploadID,
        StorageClass:     "STANDARD",
        PartNumberMarker: partNumberMarker,
        MaxParts:         maxParts,
        IsTruncated:      isTruncated,
        Parts:            make([]Part, len(parts)),
    }

    // Initiator と Owner（簡易実装）
    result.Initiator = Owner{ID: "anonymous", DisplayName: "anonymous"}
    result.Owner = Owner{ID: "anonymous", DisplayName: "anonymous"}

    // パート情報を変換
    for i, part := range parts {
        result.Parts[i] = Part{
            PartNumber:   part.PartNumber,
            LastModified: part.LastModified.UTC().Format(time.RFC3339),
            ETag:         part.ETag,
            Size:         part.Size,
        }
    }

    // NextPartNumberMarker の設定
    if isTruncated && len(parts) > 0 {
        result.NextPartNumberMarker = parts[len(parts)-1].PartNumber
    }

    // XML レスポンスを返す
    w.Header().Set("Content-Type", "application/xml")
    w.WriteHeader(http.StatusOK)
    xml.NewEncoder(w).Encode(result)
}
```

### 5. ルーティングの修正

`handleObjectOperation` 内で ListParts へのルーティングを追加:

```go
func (h *Handler) handleObjectOperation(w http.ResponseWriter, r *http.Request, bucket, key string) {
    query := r.URL.Query()

    // ListParts の検出
    if uploadID := query.Get("uploadId"); uploadID != "" {
        if r.Method == http.MethodGet {
            // partNumber がない場合は ListParts
            if query.Get("partNumber") == "" {
                h.handleListParts(w, r, bucket, key)
                return
            }
        }
        // その他のマルチパート操作...
    }
    // ...
}
```

## 受け入れ条件
- [x] ListParts API が実装され、GET /{bucket}/{key}?uploadId={uploadId} でアクセス可能
- [x] ページネーション（max-parts, part-number-marker）が正しく動作する
- [x] アップロード済みのパート情報（PartNumber, Size, ETag, LastModified）が正確に返される
- [x] uploadId が存在しない場合、NoSuchUpload エラーが返される
- [x] XML レスポンスが S3 仕様に準拠している
- [x] ユニットテストが追加され、すべてパスする
- [x] 統合テストが追加され、AWS SDK からの呼び出しが成功する
- [x] 既存のテストがすべてパスする

## テスト
- [x] ユニットテスト: pkg/storage/localfs_test.go に TestListParts を追加
- [ ] ユニットテスト: pkg/s3/handler_test.go に TestHandleListParts を追加（注: handler_test.go に専用のテストはないが、統合テストでカバー）
- [x] 統合テスト: pkg/integration/integration_test.go に TestListPartsIntegration を追加

### テストケース
1. 正常系: 複数パートのリスト取得
2. ページネーション: max-parts と part-number-marker の動作確認
3. エラー系: 存在しない uploadId
4. エラー系: バケットが存在しない
5. 境界値: 0 パート、1 パート、1000 パート以上

## 補足

### パートメタデータの保存方式
現在の実装では、UploadPart 時にパートデータ（part-{number}.dat）のみ保存していますが、
ListParts で ETag を返すためには、メタデータファイル（part-{number}.meta）も保存する必要があります。

UploadPart の実装を修正し、以下の情報を JSON で保存:
```json
{
  "etag": "\"d41d8cd98f00b204e9800998ecf8427e\"",
  "size": 5242880,
  "last_modified": "2024-01-01T00:00:00Z"
}
```

### パフォーマンスの考慮
- パート数が多い場合、ファイルシステムの ReadDir が遅くなる可能性があります
- 将来的には、パート情報をインデックス化することを検討

## ステータス
Status: DONE

## 実装完了情報
- 実装コミット: eadf81d Implement ListParts API for multipart uploads
- 実装日: 2025-12-31 (推定)
- 実装箇所:
  - pkg/storage/types.go:108 - ListParts メソッド定義
  - pkg/storage/types.go:67-73 - PartInfo 構造体定義
  - pkg/storage/localfs.go:1006 - LocalFS での ListParts 実装
  - pkg/s3/types.go:140-164 - ListPartsResult および Part XML型定義
  - pkg/s3/handler.go:1067-1140 - handleListParts ハンドラー実装
  - pkg/s3/handler.go:376-378 - ルーティング実装
- テスト:
  - pkg/storage/localfs_test.go:793 - TestListParts
  - pkg/integration/integration_test.go:1539 - TestListPartsIntegration
