# マルチパートアップロード機能の実装

## 背景/目的

現在のmassive-storageは通常のPutObject APIのみをサポートしており、大容量ファイル（5GB以上）のアップロードや、ネットワーク障害時のアップロード再開が困難です。S3互換のマルチパートアップロード機能を実装することで、以下を実現します：

- 大容量ファイル（最大5TB）のアップロード対応
- アップロードの中断と再開
- 並列アップロードによる高速化
- AWS SDKやMinIO SDKなどの既存ツールとの互換性

## スコープ

- 対象: AWS S3互換の4つのマルチパートアップロードAPI実装 (InitiateMultipartUpload, UploadPart, CompleteMultipartUpload, AbortMultipartUpload)、LocalFSストレージバックエンドでの実装、マルチパート用ETag計算、単体テスト・統合テストの実装
- 対象外: ListMultipartUploads API、ListParts API、古いアップロードセッションの自動クリーンアップ、CopyObjectPart API、他のストレージバックエンドへの対応

## 変更内容

### 1. データ構造の追加 (pkg/storage/types.go)

```go
// マルチパートアップロードセッション情報
type MultipartUploadSession struct {
    UploadID       string         `json:"upload_id"`
    Bucket         string         `json:"bucket"`
    Key            string         `json:"key"`
    InitiatedTime  time.Time      `json:"initiated_time"`
    Metadata       ObjectMetadata `json:"metadata"`
}

// パート情報
type PartInfo struct {
    PartNumber   int        `json:"part_number"`
    ETag         string     `json:"etag"`
    Size         int64      `json:"size"`
    LastModified time.Time  `json:"last_modified"`
    Checksums    *Checksums `json:"checksums,omitempty"`
}

// CompleteMultipartUploadのリクエスト
type CompletedPart struct {
    PartNumber int    `json:"part_number"`
    ETag       string `json:"etag"`
}
```

### 2. Storageインターフェースの拡張 (pkg/storage/types.go)

```go
type Storage interface {
    // 既存のメソッド...

    // マルチパートアップロード
    InitiateMultipartUpload(bucket, key string, metadata ObjectMetadata) (uploadID string, err error)
    UploadPart(bucket, key, uploadID string, partNumber int, data io.Reader) (*PartInfo, error)
    CompleteMultipartUpload(bucket, key, uploadID string, parts []CompletedPart) (*ObjectMetadata, error)
    AbortMultipartUpload(bucket, key, uploadID string) error
}
```

### 3. LocalFS実装 (pkg/storage/localfs.go)

**ストレージ構造:**
```
{rootDir}/{bucket}/
├── .uploads/                           # マルチパートアップロード専用
│   └── {uploadId}/
│       ├── session.json                # セッションメタデータ
│       └── parts/
│           ├── part-00001
│           ├── part-00001.metadata.json
│           └── ...
└── {object-key}                        # 完成したオブジェクト
```

**実装メソッド:**
- `InitiateMultipartUpload()`: uploadID生成、`.uploads/{uploadId}/`作成、session.json保存
- `UploadPart()`: パートデータ保存、チェックサム計算（MD5, CRC64NVME）、ETag返却
- `CompleteMultipartUpload()`: パート結合、マルチパートETag計算、最終オブジェクト作成、クリーンアップ
- `AbortMultipartUpload()`: `.uploads/{uploadId}/`削除

**チェックサム処理:**
- 各パートアップロード時にMD5とCRC64NVMEを自動計算（既存のpkg/checksum/checksum.go活用）
- x-amz-checksum-crc64nvmeヘッダーでクライアント指定のチェックサム検証をサポート
- チェックサム不一致時にInvalidDigestエラーを返却
- UploadPartレスポンスでx-amz-checksum-crc64nvmeヘッダーを返却

**マルチパートETag計算:**
```go
func calculateMultipartETag(parts []PartInfo) string {
    h := md5.New()
    for _, part := range parts {
        etag, _ := hex.DecodeString(part.ETag)
        h.Write(etag)
    }
    hash := hex.EncodeToString(h.Sum(nil))
    return fmt.Sprintf("%s-%d", hash, len(parts))
}
```

### 4. S3 APIハンドラー (pkg/s3/handler.go)

**ルーティング拡張:**
- `?uploads` クエリパラメータで InitiateMultipartUpload へルーティング
- `?uploadId&partNumber` で UploadPart へルーティング
- `?uploadId` (POST) で CompleteMultipartUpload へルーティング
- `?uploadId` (DELETE) で AbortMultipartUpload へルーティング

**ハンドラー実装:**
- `handleInitiateMultipartUpload()`: メタデータパース、uploadID取得、XML返却
- `handleUploadPart()`: partNumber検証、チェックサムヘッダー検証、データアップロード、ETag/チェックサムヘッダー返却
- `handleCompleteMultipartUpload()`: XMLパース、パートリスト検証、完了処理
- `handleAbortMultipartUpload()`: 削除処理、204 No Content返却

### 5. XML型定義 (pkg/s3/types.go)

```go
type InitiateMultipartUploadResult struct {
    XMLName  xml.Name `xml:"http://s3.amazonaws.com/doc/2006-03-01/ InitiateMultipartUploadResult"`
    Bucket   string   `xml:"Bucket"`
    Key      string   `xml:"Key"`
    UploadID string   `xml:"UploadId"`
}

type CompleteMultipartUpload struct {
    XMLName xml.Name        `xml:"CompleteMultipartUpload"`
    Parts   []CompletedPart `xml:"Part"`
}

type CompletedPart struct {
    PartNumber int    `xml:"PartNumber"`
    ETag       string `xml:"ETag"`
}

type CompleteMultipartUploadResult struct {
    XMLName  xml.Name `xml:"http://s3.amazonaws.com/doc/2006-03-01/ CompleteMultipartUploadResult"`
    Location string   `xml:"Location"`
    Bucket   string   `xml:"Bucket"`
    Key      string   `xml:"Key"`
    ETag     string   `xml:"ETag"`
}
```

### 6. エラー処理 (pkg/s3/errors.go)

```go
const (
    ErrCodeNoSuchUpload     = "NoSuchUpload"
    ErrCodeInvalidPart      = "InvalidPart"
    ErrCodeInvalidPartOrder = "InvalidPartOrder"
    ErrCodeEntityTooSmall   = "EntityTooSmall"
)
```

### 7. セキュリティとバリデーション

- **UploadID生成**: crypto/randを使用した安全なランダムID（UUID v4形式）
- **パス検証**: 既存のvalidateBucketName(), validateObjectKey()を再利用
- **uploadID検証**: 英数字、ハイフン、チルダのみ許可
- **パートサイズ検証**: 最小5MB（最後のパートを除く）、最大5GB、パート数1～10,000
- **パストラバーサル防止**: 既存のpath sanitization活用

## 受け入れ条件

- [ ] pkg/storage/types.goに新しい型定義が追加されている
- [ ] pkg/storage/localfs.goに4つのメソッドが実装されている
- [ ] InitiateMultipartUploadでuploadIDが正しく生成される
- [ ] UploadPartでパートが保存され、正しいETag・チェックサム（MD5, CRC64NVME）が返される
- [ ] UploadPart時にx-amz-checksum-crc64nvmeヘッダーによるチェックサム検証が動作する
- [ ] チェックサム不一致時にInvalidDigestエラーが返される
- [ ] CompleteMultipartUploadでパートが結合され、マルチパートETagが計算される
- [ ] AbortMultipartUploadでクリーンアップが実行される
- [ ] pkg/s3/types.goにXML型が追加されている
- [ ] pkg/s3/handler.goにルーティングが追加されている
- [ ] 4つのハンドラーメソッドが実装されている
- [ ] pkg/s3/errors.goに新しいエラーコードが追加されている
- [ ] 単体テスト(localfs_test.go)が全てパスする
- [ ] 統合テスト(handler_test.go)が実装されている
- [ ] MinIO SDK (minio-go/v7)で実際のアップロードが成功する
- [ ] AWS SDK for Goで実際のアップロードが成功する

## テスト

- [ ] TestInitiateMultipartUpload: uploadID生成、ディレクトリ作成、メタデータ保存
- [ ] TestUploadPart: パート保存、ETag計算、チェックサム（MD5, CRC64NVME）計算、メタデータ保存
- [ ] TestUploadPartOverwrite: 同じpartNumberで上書きアップロード
- [ ] TestUploadPartWithChecksum: x-amz-checksum-crc64nvmeヘッダーによる検証
- [ ] TestUploadPartChecksumMismatch: チェックサム不一致時のInvalidDigestエラー
- [ ] TestCompleteMultipartUpload: パート結合、マルチパートETag計算
- [ ] TestCompleteMultipartUploadSinglePart: 1パートのみの場合
- [ ] TestCompleteMultipartUploadMultipleParts: 複数パートの場合
- [ ] TestAbortMultipartUpload: クリーンアップ
- [ ] TestAbortMultipartUploadNotFound: 存在しないuploadIDのエラー処理
- [ ] TestCompleteMultipartUploadMissingPart: 存在しないパートのエラー処理
- [ ] TestCompleteMultipartUploadInvalidETag: ETag不一致のエラー処理
- [ ] TestCompleteMultipartUploadInvalidOrder: パート順序不正のエラー処理
- [ ] TestInitiateMultipartUploadHandler: XMLレスポンス検証
- [ ] TestUploadPartHandler: ETagヘッダー・チェックサムヘッダー検証
- [ ] TestUploadPartHandlerWithChecksum: クライアント指定チェックサム検証
- [ ] TestCompleteMultipartUploadHandler: 完全なフロー検証
- [ ] TestAbortMultipartUploadHandler: 204レスポンス検証
- [ ] TestMultipartUploadWithAuth: 認証付きリクエスト
- [ ] TestMultipartUploadParallelParts: 並列アップロード
- [ ] TestMultipartUploadLargeFile: 大容量ファイル（100MB以上）

## 補足

### 実装の順序

1. pkg/storage/types.goに型定義追加
2. pkg/storage/localfs.goにヘルパー関数実装 (generateUploadID, getUploadPath, getPartPath, calculateMultipartETag)
3. 4つのメソッド実装
4. 単体テスト作成
5. pkg/s3/types.goにXML型追加
6. pkg/s3/handler.goにルーティングロジック追加
7. 4つのハンドラーメソッド実装
8. pkg/s3/errors.goにエラーコード追加
9. 統合テスト作成
10. MinIO SDK/AWS SDKでの実テスト

### 参考資料

**AWS S3 API仕様:**
- [CreateMultipartUpload API](https://docs.aws.amazon.com/AmazonS3/latest/API/API_CreateMultipartUpload.html)
- [UploadPart API](https://docs.aws.amazon.com/AmazonS3/latest/API/API_UploadPart.html)
- [CompleteMultipartUpload API](https://docs.aws.amazon.com/AmazonS3/latest/API/API_CompleteMultipartUpload.html)
- [Multipart Upload Overview](https://docs.aws.amazon.com/AmazonS3/latest/userguide/mpuoverview.html)

**MinIO実装:**
- [MinIO Object Multipart Handlers](https://github.com/minio/minio/blob/master/cmd/object-multipart-handlers.go)

**既存コードの活用:**
- アトミックファイル書き込み: localfs.go:343-385 (temp file + rename pattern)
- チェックサム計算: pkg/checksum/checksum.go (MD5, CRC64NVME対応済み)
- チェックサム検証: 既存のPutObject実装を参考にx-amz-checksum-*ヘッダー処理を実装
- AWS Signature V4認証: pkg/s3/auth.go
- メタデータJSON管理: localfs.go (*.metadata.json pattern)

**Issue #005との関連:**
- Issue #005で実装したCRC64NVME対応をマルチパートアップロードでも活用
- 既存のchecksum.Calculator, checksum.NewCalculator()を使用
- x-amz-checksum-crc64nvmeヘッダー処理ロジックを再利用

### 将来的な拡張案

- ListMultipartUploads API: 進行中のアップロード一覧取得
- ListParts API: アップロード済みパートの一覧取得
- 自動クリーンアップ: 古いセッションの定期削除
- CopyObjectPart API: 既存オブジェクトからのパートコピー
- ストレージバックエンド拡張: S3、GCS等への対応

## ステータス

Status: TODO
