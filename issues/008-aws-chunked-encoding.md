# AWS Chunked Encoding対応

## 背景/目的

現在のmassive-storageは標準的なHTTPリクエストボディの処理のみをサポートしています。AWS SDKは大容量データのアップロード時に`Content-Encoding: aws-chunked`を使用し、データをチャンク形式で送信することがあります。この機能を実装することで、AWS SDKとの互換性を向上させ、より効率的なデータ転送を実現します。

AWS Chunked Encodingは以下のユースケースで使用されます：
- ストリーミングアップロード（サイズ事前不明）
- 署名付きトレーラーヘッダー（STREAMING-AWS4-HMAC-SHA256-PAYLOAD-TRAILER）
- 大容量ファイルのメモリ効率的な転送

## スコープ

- 対象:
  - `Content-Encoding: aws-chunked`のデコード処理実装
  - `x-amz-content-sha256: STREAMING-AWS4-HMAC-SHA256-PAYLOAD-TRAILER`ヘッダー対応
  - `x-amz-trailer`ヘッダー対応
  - トレーラーヘッダーのパースと検証
  - PutObject、UploadPartでのaws-chunked対応
  - 単体テスト・統合テストの実装
  - 仕様調査とドキュメント作成

- 対象外:
  - aws-chunkedを使用したレスポンス生成（サーバー→クライアント方向）
  - 他のエンコーディング形式（gzip, deflate等）
  - ListMultipartUploads、ListParts等の他のAPI

## 変更内容

### 1. AWS Chunked Encoding仕様まとめ（調査完了）

**参考資料:**
- [AWS Signature V4 - Chunked Upload](https://docs.aws.amazon.com/AmazonS3/latest/API/sigv4-streaming.html)
- [AWS Signature V4 - Streaming with Trailers](https://docs.aws.amazon.com/AmazonS3/latest/API/sigv4-streaming-trailers.html)

#### チャンクフォーマット

```
string(IntHexBase(chunk-size)) + ";chunk-signature=" + signature + \r\n + chunk-data + \r\n
```

**例:**
```
10000;chunk-signature=ad80c730a21e5b8d04586a2213dd63b9a0e99e0e2307b0ade35a65485a288648\r\n
<65536バイトのデータ>\r\n
```

**詳細:**
- **サイズ**: 10進数の整数を16進数に変換（65536 → "10000"）
- **最小チャンクサイズ**: 8 KB（推奨: 64 KB）
- **署名**: セミコロン後に`chunk-signature=`プレフィックス付き
- **最終チャンク**: サイズ0のチャンク（データなし、メタデータのみ）

#### 必須リクエストヘッダー

**基本的なチャンクアップロード（トレーラーなし）:**
- `Content-Encoding: aws-chunked`
- `x-amz-content-sha256: STREAMING-AWS4-HMAC-SHA256-PAYLOAD`
- `x-amz-decoded-content-length: <実際のデータサイズ>`
- `Content-Length: <チャンクメタデータ込みの総サイズ>`
- `x-amz-date: <ISO 8601形式のタイムスタンプ>`

**トレーラー付きチャンクアップロード:**
- `Content-Encoding: aws-chunked`
- `x-amz-content-sha256: STREAMING-AWS4-HMAC-SHA256-PAYLOAD-TRAILER`
- `x-amz-decoded-content-length: <実際のデータサイズ>`
- `Content-Length: <チャンクメタデータ込みの総サイズ>`
- `x-amz-trailer: <トレーラーヘッダー名のカンマ区切りリスト>`（例: `x-amz-checksum-crc32c`）
- `x-amz-date: <ISO 8601形式のタイムスタンプ>`

**複合エンコーディング:**
- `Content-Encoding: aws-chunked, gzip`（gzip等の他のエンコーディングと組み合わせ可能）

#### 署名計算方法

**チャンク署名（STREAMING-AWS4-HMAC-SHA256-PAYLOAD）:**
- 各チャンクの署名は前のチャンクの署名に依存: `signature(chunk n) = F(chunk n, signature(chunk n-1))`
- 最初のチャンクはシード署名（Authorizationヘッダーの署名）を使用
- String-to-sign: アルゴリズム識別子、タイムスタンプ、スコープ、前の署名、空ハッシュ、現在のチャンクデータのハッシュ
- HMAC-SHA256で署名計算

**トレーラー署名（AWS4-HMAC-SHA256-TRAILER）:**
- トレーラーチャンクは最終チャンク（サイズ0）の後に送信
- プレフィックス: `AWS4-HMAC-SHA256-TRAILER`（データチャンクの`AWS4-HMAC-SHA256-PAYLOAD`とは異なる）
- トレーラーヘッダーのフォーマット: `header-name:base64-value\n`（余分な空白なし）

#### トレーラーヘッダー

**サポートされるトレーラー:**
- `x-amz-checksum-crc32c`: CRC32Cチェックサム（Base64エンコード）
- `x-amz-checksum-crc64nvme`: CRC64NVMEチェックサム（Base64エンコード）
- `x-amz-checksum-sha1`: SHA-1チェックサム（Base64エンコード）
- `x-amz-checksum-sha256`: SHA-256チェックサム（Base64エンコード）

**トレーラーの送信順序:**
1. 通常のチャンクを全て送信（各チャンクは署名付き）
2. サイズ0の最終チャンクを送信
3. トレーラーヘッダーを独自のチャンクとして送信

#### エラーハンドリング

- **SignatureDoesNotMatch**: チャンク署名が不一致
- **InvalidDigest**: チェックサム不一致（トレーラー検証時）
- **InvalidRequest**: 不正なヘッダー組み合わせ（例: `aws-chunked`なのに`x-amz-content-sha256`が`STREAMING-*`でない）
- **MissingSecurityHeader**: 必須ヘッダーの欠落

### 2. pkg/chunked パッケージの作成

**pkg/chunked/reader.go:**
```go
package chunked

import (
    "bufio"
    "bytes"
    "encoding/hex"
    "fmt"
    "io"
    "strconv"
    "strings"
)

// ChunkedReader はaws-chunkedエンコーディングをデコードするio.Reader
type ChunkedReader struct {
    reader        *bufio.Reader
    currentChunk  []byte
    currentPos    int
    trailers      map[string]string
    finished      bool
    totalRead     int64
}

// NewChunkedReader はaws-chunked形式のリーダーを作成
func NewChunkedReader(r io.Reader) *ChunkedReader {
    return &ChunkedReader{
        reader:   bufio.NewReader(r),
        trailers: make(map[string]string),
    }
}

// Read はio.Readerインターフェースを実装
func (cr *ChunkedReader) Read(p []byte) (n int, err error) {
    // チャンクデコードロジック
    // 1. チャンクサイズ読み取り（16進数）
    // 2. チャンク署名検証（オプション）
    // 3. データ読み取り
    // 4. 最後のチャンク（サイズ0）でトレーラー読み取り
}

// Trailers はトレーラーヘッダーを返す
func (cr *ChunkedReader) Trailers() map[string]string {
    return cr.trailers
}
```

**pkg/chunked/signature.go:**
```go
// ChunkSignatureVerifier はチャンク署名の検証を行う
type ChunkSignatureVerifier struct {
    secretKey     string
    region        string
    service       string
    datetime      string
    seedSignature string
    previousSig   string
}

// VerifyChunkSignature はチャンク署名を検証
func (v *ChunkSignatureVerifier) VerifyChunkSignature(
    chunkData []byte,
    signature string,
) error {
    // AWS Signature V4のチャンク署名検証
    // String-to-sign計算
    // HMAC-SHA256による署名計算
    // 比較検証
}
```

### 3. S3ハンドラーの拡張 (pkg/s3/handler.go)

**PutObject、UploadPartハンドラーの修正:**
```go
func (h *S3Handler) handlePutObject(w http.ResponseWriter, r *http.Request, bucket, key string) {
    // Content-Encodingヘッダーをチェック
    contentEncoding := r.Header.Get("Content-Encoding")

    var bodyReader io.Reader = r.Body
    var trailers map[string]string

    if contentEncoding == "aws-chunked" {
        // x-amz-content-sha256がSTREAMING-*であることを確認
        contentSHA256 := r.Header.Get("x-amz-content-sha256")
        if !strings.HasPrefix(contentSHA256, "STREAMING-AWS4-") {
            writeError(w, ErrInvalidRequest, "Invalid x-amz-content-sha256 for aws-chunked")
            return
        }

        // x-amz-trailerヘッダーをパース
        expectedTrailers := parseTrailerHeader(r.Header.Get("x-amz-trailer"))

        // ChunkedReaderでデコード
        chunkedReader := chunked.NewChunkedReader(r.Body)
        bodyReader = chunkedReader

        // 署名検証が必要な場合
        if contentSHA256 == "STREAMING-AWS4-HMAC-SHA256-PAYLOAD-TRAILER" {
            // 署名検証ロジック（pkg/s3/auth.goと連携）
        }

        defer func() {
            trailers = chunkedReader.Trailers()
            // トレーラーのチェックサム検証
            validateTrailers(trailers, expectedTrailers)
        }()
    }

    // 既存のPutObjectロジック
    // bodyReaderからデータを読み取り
}
```

### 4. エンドポイント対応状況テーブル（調査完了）

| エンドポイント | aws-chunked対応 | STREAMING-PAYLOAD対応 | トレーラー対応 | 優先度 | 備考 |
|---------------|----------------|---------------------|--------------|--------|------|
| **PutObject** | ✓必須 | ✓必須 | ✓必須 | **High** | AWS公式ドキュメントで明示的にサポート。基本的なオブジェクトアップロード。 |
| **UploadPart** | ✓必須 | ✓必須 | ✓必須 | **High** | マルチパートアップロードの各パート。PutObjectと同様の処理が必要。 |
| **CreateMultipartUpload** | ✓対応（ディレクトリバケットのみ） | ✓対応 | ✓対応 | Medium | AWS公式ドキュメントでディレクトリバケットでのaws-chunkedサポートを明示。通常バケットでは不要。 |
| CompleteMultipartUpload | ✗対応不要 | ✗対応不要 | ✗対応不要 | Low | リクエストボディはXML形式。`Content-Type: application/x-www-form-urlencoded`は不可だが、aws-chunkedも不要。 |
| **PostObject** | ✗対応不要 | ✗対応不要 | ✗対応不要 | Low | ブラウザベースのフォームアップロード（multipart/form-data）。aws-chunkedは使用されない。大容量ファイルにはMultipart Upload推奨。 |
| GetObject | ✗対応不要 | ✗対応不要 | ✗対応不要 | - | レスポンス生成のみ。リクエストボディなし。 |
| DeleteObject | ✗対応不要 | ✗対応不要 | ✗対応不要 | - | リクエストボディなし。 |
| ListObjects | ✗対応不要 | ✗対応不要 | ✗対応不要 | - | リクエストボディなし。 |
| AbortMultipartUpload | ✗対応不要 | ✗対応不要 | ✗対応不要 | - | リクエストボディなし。 |

**結論:**
- **実装必須**: PutObject、UploadPart
- **検討対象**: CreateMultipartUpload（ディレクトリバケット対応時）
- **対応不要**: PostObject、CompleteMultipartUpload、その他のAPI

**参考:**
- [AWS S3 API - Chunked Upload (SigV4)](https://docs.aws.amazon.com/AmazonS3/latest/API/sigv4-streaming.html) - PutObjectでの使用を明示
- [AWS S3 API - CreateMultipartUpload](https://docs.aws.amazon.com/AmazonS3/latest/API/API_CreateMultipartUpload.html) - ディレクトリバケットでのaws-chunkedサポート
- [AWS S3 API - CompleteMultipartUpload](https://docs.aws.amazon.com/AmazonS3/latest/API/API_CompleteMultipartUpload.html) - XMLリクエストボディのみ

## 受け入れ条件

- [x] AWS Chunked Encodingの仕様がドキュメント化されている
- [x] 対応が必要なエンドポイントの一覧がテーブル形式でまとめられている
- [ ] pkg/chunked/reader.goが実装されている
- [ ] pkg/chunked/signature.goが実装されている
- [ ] ChunkedReaderがio.Readerインターフェースを正しく実装している
- [ ] チャンクサイズのパースが正しく動作する
- [ ] データ部分が正しくデコードされる
- [ ] トレーラーヘッダーが正しくパースされる
- [ ] 署名検証が正しく動作する（STREAMING-AWS4-HMAC-SHA256-PAYLOAD-TRAILER）
- [ ] PutObjectでaws-chunkedが正しく処理される
- [ ] UploadPartでaws-chunkedが正しく処理される
- [ ] x-amz-trailerヘッダーが正しく処理される
- [ ] トレーラーのチェックサム検証が動作する
- [ ] 単体テスト(chunked_test.go)が全てパスする
- [ ] 統合テスト(handler_test.go)が実装されている
- [ ] AWS SDK for Goでaws-chunkedを使用したアップロードが成功する

## テスト

- [ ] TestChunkedReaderSimple: 単一チャンクのデコード
- [ ] TestChunkedReaderMultipleChunks: 複数チャンクのデコード
- [ ] TestChunkedReaderWithTrailers: トレーラーヘッダーのパース
- [ ] TestChunkedReaderZeroSizeChunk: サイズ0のチャンク処理
- [ ] TestChunkedReaderInvalidFormat: 不正なフォーマットのエラー処理
- [ ] TestChunkSignatureVerification: チャンク署名検証
- [ ] TestChunkSignatureInvalid: 署名不一致のエラー処理
- [ ] TestPutObjectWithAwsChunked: PutObjectでのaws-chunked処理
- [ ] TestPutObjectWithStreamingPayload: STREAMING-PAYLOAD対応
- [ ] TestPutObjectWithTrailers: トレーラーヘッダー処理
- [ ] TestUploadPartWithAwsChunked: UploadPartでのaws-chunked処理
- [ ] TestAwsChunkedChecksumValidation: トレーラーのチェックサム検証
- [ ] TestAwsChunkedWithAuth: 認証付きリクエスト
- [ ] TestAwsChunkedLargeData: 大容量データ（100MB以上）
- [ ] TestAwsSDKIntegration: AWS SDK for Goでの実際のアップロード

## 補足

### 実装の順序

1. Web調査と仕様ドキュメント作成
2. 対応エンドポイント一覧テーブル作成
3. pkg/chunked/reader.go実装
4. pkg/chunked/signature.go実装
5. 単体テスト作成
6. pkg/s3/handler.goにaws-chunked処理追加
7. PutObjectハンドラー修正
8. UploadPartハンドラー修正
9. 統合テスト作成
10. AWS SDKでの実テスト

### 参考資料

**調査すべきAWS公式ドキュメント:**
- AWS Signature Version 4 Streaming API
- Amazon S3 REST API - PutObject
- Amazon S3 REST API - UploadPart
- AWS SDK実装（aws-sdk-go-v2のソースコード）

**調査すべきOSS実装:**
- MinIO - aws-chunked実装
- Garage - Rustベースのs3互換実装
- s3proxy - JavaベースのS3プロキシ

**チャンクフォーマット例:**
```
<chunk-size>;chunk-signature=<signature>\r\n
<chunk-data>\r\n
...
0;chunk-signature=<signature>\r\n
<trailer-header-name>:<trailer-header-value>\r\n
...\r\n
```

### 将来的な拡張案

- 送信方向のaws-chunked対応（GetObjectレスポンス等）
- 他のエンコーディング形式のサポート
- チャンクサイズの最適化設定
- ストリーミングパフォーマンスの監視とメトリクス

## ステータス

Status: TODO
