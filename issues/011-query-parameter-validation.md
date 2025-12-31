# クエリパラメータ検証の改善

## 背景/目的
現在の実装では、S3 APIの各エンドポイントにおいて必要なクエリパラメータの検証が不十分です。
特に `handleListObjectsV2` では `list-type=2` パラメータの検証が行われておらず、
仕様に準拠していないリクエストでも処理されてしまう問題があります。

これにより、以下のような問題が発生する可能性があります：
- S3 APIの仕様に準拠しない動作
- 意図しないエンドポイントの呼び出し
- AWS SDKとの互換性問題
- エラーメッセージの不明確さ

本issueでは、すべてのエンドポイントにおけるクエリパラメータとヘッダーの検証を改善します。

## スコープ
- 対象:
  - ListObjectsV2の `list-type=2` パラメータ検証
  - マルチパートアップロード関連のパラメータ検証
  - サポートされていないクエリパラメータの検出と適切なエラー返却
  - 空文字列パラメータのバリデーション
  - 各操作に必要なパラメータの明示的な検証

- 対象外:
  - 新しいS3 API操作の実装（acl, tagging, versioning等）
  - パラメータ値の詳細なビジネスロジック検証（既存の実装で対応済み）

## 発見された問題

### CRITICAL（必須修正）

#### 1. ListObjectsV2の `list-type=2` パラメータ検証が欠けている

**現状**:
- `GET /{bucket}` リクエストはすべて `handleListObjectsV2` にルーティングされる
- `list-type` パラメータの検証が行われていない
- `GET /bucket` や `GET /bucket?list-type=1` でも ListObjectsV2 として処理される

**S3仕様**:
- ListObjectsV2: `list-type=2` が**必須**
- ListObjects v1: パラメータなし、または `marker` パラメータを使用

**問題箇所**: [handler.go:128-146](pkg/s3/handler.go#L128-L146)

```go
func (h *Handler) handleBucketOperation(w http.ResponseWriter, r *http.Request, bucket string) {
    switch r.Method {
    case http.MethodGet:
        // ListObjectsV2
        h.handleListObjectsV2(w, r, bucket)  // ← list-typeの検証なし！
```

**影響**:
- AWS SDKからの呼び出しは動作するが、仕様に準拠していない
- ListObjects v1との区別ができない
- 将来的にv1を実装する場合に問題になる

**修正方法**:
```go
case http.MethodGet:
    listType := r.URL.Query().Get("list-type")
    if listType == "2" {
        h.handleListObjectsV2(w, r, bucket)
    } else if listType == "" || listType == "1" {
        // ListObjects v1は未実装
        WriteErrorResponse(w, ErrCodeNotImplemented, "/"+bucket)
    } else {
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket)
    }
```

#### 2. マルチパートアップロードのパラメータ空文字列検証

**現状**:
- `uploadId` や `partNumber` が空文字列でも処理が進む
- ストレージレイヤーでエラーになるか、予期しない動作をする可能性

**問題箇所**:
- [handler.go:316](pkg/s3/handler.go#L316): `uploadID := query.Get("uploadId")` - 空文字列チェックなし
- [handler.go:318](pkg/s3/handler.go#L318): `partNumberStr := query.Get("partNumber")` - 空文字列チェックなし

**現状のコード**:
```go
uploadID := query.Get("uploadId")
if uploadID != "" {  // ← 空文字列の場合はスキップされるが、明示的なエラーなし
    partNumberStr := query.Get("partNumber")

    if partNumberStr != "" {  // ← 空文字列の場合の処理が不明確
        // UploadPart
        if r.Method == http.MethodPut {
            h.handleUploadPart(w, r, bucket, key, uploadID, partNumberStr)
```

**修正方法**:
各ハンドラーの先頭で明示的に検証：

```go
func (h *Handler) handleUploadPart(w http.ResponseWriter, r *http.Request, bucket, key, uploadID, partNumberStr string) {
    // Validate uploadID and partNumber are not empty
    if uploadID == "" || partNumberStr == "" {
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
        return
    }

    // Parse part number
    partNumber, err := strconv.Atoi(partNumberStr)
    // ...
}
```

### HIGH（早期修正推奨）

#### 3. サポートされていないクエリパラメータの処理

**現状**:
- サポートされていないクエリパラメータ（`?acl`, `?tagging`, `?versioning` 等）がある場合、
  通常のオブジェクト操作として処理されてしまう
- 例: `PUT /bucket/key?acl` → PutObjectAcl ではなく PutObject として処理される

**S3の動作**:
- サポートされていない操作には `NotImplemented` エラーを返すべき
- または `InvalidArgument` エラーを返す

**問題箇所**:
- [handler.go:341-358](pkg/s3/handler.go#L341-L358): オブジェクト操作のルーティング
- [handler.go:128-146](pkg/s3/handler.go#L128-L146): バケット操作のルーティング

**修正方法**:

バケット操作の場合：
```go
func (h *Handler) handleBucketOperation(w http.ResponseWriter, r *http.Request, bucket string) {
    query := r.URL.Query()

    // Check for delete operation
    if _, hasDelete := query["delete"]; hasDelete {
        if r.Method == http.MethodPost {
            h.handleDeleteObjects(w, r, bucket)
            return
        }
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket)
        return
    }

    // Check for other unsupported query parameters
    unsupportedParams := []string{
        "versioning", "acl", "cors", "website", "logging", "policy",
        "location", "lifecycle", "replication", "tagging", "requestPayment",
        "analytics", "metrics", "inventory", "encryption", "accelerate",
        "notification", "object-lock", "intelligent-tiering", "ownership-controls",
    }

    for _, param := range unsupportedParams {
        if _, exists := query[param]; exists {
            WriteErrorResponse(w, ErrCodeNotImplemented, "/"+bucket)
            return
        }
    }

    switch r.Method {
    case http.MethodHead:
        h.handleHeadBucket(w, r, bucket)
    case http.MethodGet:
        // Validate list-type for ListObjectsV2
        listType := query.Get("list-type")
        if listType == "2" {
            h.handleListObjectsV2(w, r, bucket)
        } else if listType == "" || listType == "1" {
            WriteErrorResponse(w, ErrCodeNotImplemented, "/"+bucket)
        } else {
            WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket)
        }
    // ...
    }
}
```

オブジェクト操作の場合：
```go
func (h *Handler) handleObjectOperation(w http.ResponseWriter, r *http.Request, bucket, key string) {
    query := r.URL.Query()

    // Multipart upload operations (existing code)
    if _, hasUploads := query["uploads"]; hasUploads {
        // ...
    }

    uploadID := query.Get("uploadId")
    if uploadID != "" {
        // ...
    }

    // Check for unsupported query parameters before regular operations
    unsupportedParams := []string{
        "acl", "tagging", "torrent", "restore", "select", "select-type",
        "retention", "legal-hold", "attributes",
    }

    for _, param := range unsupportedParams {
        if _, exists := query[param]; exists {
            WriteErrorResponse(w, ErrCodeNotImplemented, "/"+bucket+"/"+key)
            return
        }
    }

    // Regular object operations
    switch r.Method {
    // ...
    }
}
```

#### 4. バケット操作での追加クエリパラメータの検出

**現状**:
- `GET /bucket?versioning`, `GET /bucket?acl` などのリクエストがすべて ListObjectsV2 として処理される

**影響**:
- クライアントが想定していない動作をする
- エラーメッセージが不明確

#### 5. UploadPartの最小サイズ検証

**S3仕様**:
- 各パート（最後のパート以外）は最低5MBである必要がある
- 最後のパートは任意のサイズでよい

**現状**:
- サイズ検証が行われていない（最大5GBの検証のみ）

**問題箇所**: [handler.go:689-693](pkg/s3/handler.go#L689-L693)

**修正方法**:
```go
// Check part size constraints
// S3 requires parts to be at least 5MB except for the last part
// We cannot determine if this is the last part at upload time,
// so we'll enforce this during CompleteMultipartUpload
// However, we can warn if the part is suspiciously small
const minPartSize = 5 * 1024 * 1024 // 5MB

if contentLength > 0 && contentLength < minPartSize {
    // Log warning but allow - will be validated on complete
    // Some clients might upload small last parts
}

// Maximum part size is 5GB
if contentLength > 0 && contentLength > 5*1024*1024*1024 {
    WriteErrorResponse(w, ErrCodeEntityTooLarge, "/"+bucket+"/"+key)
    return
}
```

**Note**: 最小サイズの厳密な検証は `CompleteMultipartUpload` 時に行うべき（最後のパートかどうかを判定できるため）

### MEDIUM（中期的に対応）

#### 6. AWS Chunked Encodingヘッダーの厳密な検証

**現状**: [handler.go:430-434](pkg/s3/handler.go#L430-L434)
```go
contentSHA256 := r.Header.Get("x-amz-content-sha256")
if !strings.HasPrefix(contentSHA256, "STREAMING-AWS4-") {
    WriteErrorResponse(w, ErrCodeInvalidRequest, "/"+bucket+"/"+key)
    return
}
```

**問題**:
- プレフィックスのみチェックしており、正確な値の検証が行われていない

**修正方法**:
```go
contentSHA256 := r.Header.Get("x-amz-content-sha256")
validValues := []string{
    "STREAMING-AWS4-HMAC-SHA256-PAYLOAD",
    "STREAMING-AWS4-HMAC-SHA256-PAYLOAD-TRAILER",
}

isValid := false
for _, valid := range validValues {
    if contentSHA256 == valid {
        isValid = true
        break
    }
}

if !isValid {
    WriteErrorResponse(w, ErrCodeInvalidRequest, "/"+bucket+"/"+key)
    return
}
```

#### 7. `uploads` パラメータの値検証

**現状**:
```go
if _, hasUploads := query["uploads"]; hasUploads {
```

**問題**:
- `?uploads` は値を持たないパラメータであるべき
- `?uploads=value` も受け入れてしまう

**修正方法**:
```go
if uploadsValues, hasUploads := query["uploads"]; hasUploads {
    // uploads parameter should have no value or empty value
    if len(uploadsValues) > 1 || (len(uploadsValues) == 1 && uploadsValues[0] != "") {
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
        return
    }

    if r.Method == http.MethodPost {
        h.handleInitiateMultipartUpload(w, r, bucket, key)
        return
    }
    // ...
}
```

#### 8. ListPartsオペレーションのサポート

**現状**:
- `GET /bucket/key?uploadId=xxx` は処理されない（エラーになる）

**S3仕様**:
- `GET /bucket/key?uploadId=xxx` は ListParts 操作

**修正方法**:
```go
if uploadID != "" {
    partNumberStr := query.Get("partNumber")

    if partNumberStr != "" {
        // UploadPart
        if r.Method == http.MethodPut {
            h.handleUploadPart(w, r, bucket, key, uploadID, partNumberStr)
            return
        }
    } else {
        // Operations without partNumber
        switch r.Method {
        case http.MethodGet:
            // ListParts operation
            h.handleListParts(w, r, bucket, key, uploadID)
            return
        case http.MethodPost:
            h.handleCompleteMultipartUpload(w, r, bucket, key, uploadID)
            return
        case http.MethodDelete:
            h.handleAbortMultipartUpload(w, r, bucket, key, uploadID)
            return
        }
    }
    // ...
}
```

### LOW（将来的に検討）

#### 9. Content-Typeの厳密な検証

**現状**:
- 任意の文字列を受け入れる
- MIME typeの形式検証が行われていない

**推奨**:
- 基本的なMIME type形式の検証（`type/subtype` パターン）
- ただし、S3は任意のContent-Typeを受け入れるため、優先度は低い

#### 10. メソッド検証の明示化

**現状**:
- 一部のエラーパスが暗黙的

**推奨**:
- 各分岐で明示的にサポートされているメソッドを検証

## 変更内容

### 1. handleBucketOperationの修正

**ファイル**: [pkg/s3/handler.go](pkg/s3/handler.go)

```go
func (h *Handler) handleBucketOperation(w http.ResponseWriter, r *http.Request, bucket string) {
    query := r.URL.Query()

    // Check for DeleteObjects operation
    if _, hasDelete := query["delete"]; hasDelete {
        if r.Method == http.MethodPost {
            h.handleDeleteObjects(w, r, bucket)
            return
        }
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket)
        return
    }

    // Check for unsupported query parameters
    unsupportedParams := []string{
        "versioning", "acl", "cors", "website", "logging", "policy",
        "location", "lifecycle", "replication", "tagging", "requestPayment",
        "analytics", "metrics", "inventory", "encryption", "accelerate",
        "notification", "object-lock", "intelligent-tiering", "ownership-controls",
    }

    for _, param := range unsupportedParams {
        if _, exists := query[param]; exists {
            WriteErrorResponse(w, ErrCodeNotImplemented, "/"+bucket)
            return
        }
    }

    switch r.Method {
    case http.MethodHead:
        // HeadBucket
        h.handleHeadBucket(w, r, bucket)
    case http.MethodGet:
        // Validate list-type parameter for ListObjectsV2
        listType := query.Get("list-type")
        if listType == "2" {
            h.handleListObjectsV2(w, r, bucket)
        } else if listType == "" || listType == "1" {
            // ListObjects v1 is not implemented
            WriteErrorResponse(w, ErrCodeNotImplemented, "/"+bucket)
        } else {
            WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket)
        }
    case http.MethodPut:
        // CreateBucket
        h.handleCreateBucket(w, r, bucket)
    case http.MethodDelete:
        // DeleteBucket
        h.handleDeleteBucket(w, r, bucket)
    default:
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket)
    }
}
```

### 2. handleObjectOperationの修正

```go
func (h *Handler) handleObjectOperation(w http.ResponseWriter, r *http.Request, bucket, key string) {
    query := r.URL.Query()

    // Check for multipart upload operations
    if uploadsValues, hasUploads := query["uploads"]; hasUploads {
        // uploads parameter should have no value
        if len(uploadsValues) > 1 || (len(uploadsValues) == 1 && uploadsValues[0] != "") {
            WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
            return
        }

        // InitiateMultipartUpload
        if r.Method == http.MethodPost {
            h.handleInitiateMultipartUpload(w, r, bucket, key)
            return
        }
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
        return
    }

    uploadID := query.Get("uploadId")
    if uploadID != "" {
        partNumberStr := query.Get("partNumber")

        if partNumberStr != "" {
            // UploadPart
            if r.Method == http.MethodPut {
                h.handleUploadPart(w, r, bucket, key, uploadID, partNumberStr)
                return
            }
            WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
            return
        } else {
            // CompleteMultipartUpload, AbortMultipartUpload, or ListParts
            switch r.Method {
            case http.MethodGet:
                h.handleListParts(w, r, bucket, key, uploadID)
                return
            case http.MethodPost:
                h.handleCompleteMultipartUpload(w, r, bucket, key, uploadID)
                return
            case http.MethodDelete:
                h.handleAbortMultipartUpload(w, r, bucket, key, uploadID)
                return
            default:
                WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
                return
            }
        }
    }

    // Check for unsupported query parameters
    unsupportedParams := []string{
        "acl", "tagging", "torrent", "restore", "select", "select-type",
        "retention", "legal-hold", "attributes",
    }

    for _, param := range unsupportedParams {
        if _, exists := query[param]; exists {
            WriteErrorResponse(w, ErrCodeNotImplemented, "/"+bucket+"/"+key)
            return
        }
    }

    // Regular object operations
    switch r.Method {
    case http.MethodHead:
        // HeadObject
        h.handleHeadObject(w, r, bucket, key)
    case http.MethodGet:
        // GetObject
        h.handleGetObject(w, r, bucket, key)
    case http.MethodPut:
        // PutObject
        h.handlePutObject(w, r, bucket, key)
    case http.MethodDelete:
        // DeleteObject
        h.handleDeleteObject(w, r, bucket, key)
    default:
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
    }
}
```

### 3. 各マルチパートハンドラーでのパラメータ検証

#### handleUploadPart

```go
func (h *Handler) handleUploadPart(w http.ResponseWriter, r *http.Request, bucket, key, uploadID, partNumberStr string) {
    // Validate parameters are not empty
    if uploadID == "" || partNumberStr == "" {
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
        return
    }

    // Parse part number
    partNumber, err := strconv.Atoi(partNumberStr)
    if err != nil || partNumber < 1 || partNumber > 10000 {
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
        return
    }

    // ... rest of implementation
}
```

#### handleCompleteMultipartUpload

```go
func (h *Handler) handleCompleteMultipartUpload(w http.ResponseWriter, r *http.Request, bucket, key, uploadID string) {
    // Validate uploadID is not empty
    if uploadID == "" {
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
        return
    }

    // ... rest of implementation
}
```

#### handleAbortMultipartUpload

```go
func (h *Handler) handleAbortMultipartUpload(w http.ResponseWriter, r *http.Request, bucket, key, uploadID string) {
    // Validate uploadID is not empty
    if uploadID == "" {
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
        return
    }

    // ... rest of implementation
}
```

### 4. エラーコードの追加

**ファイル**: [pkg/s3/errors.go](pkg/s3/errors.go)

```go
ErrCodeNotImplemented = S3ErrorCode{
    Code:       "NotImplemented",
    Message:    "A header you provided implies functionality that is not implemented",
    StatusCode: http.StatusNotImplemented,
}
```

### 5. handleListPartsの実装（新規）

**Note**: これは新機能のため、別issueとして切り出すことも検討

```go
// handleListParts handles GET /{bucket}/{key}?uploadId=xxx
func (h *Handler) handleListParts(w http.ResponseWriter, r *http.Request, bucket, key, uploadID string) {
    // Validate uploadID is not empty
    if uploadID == "" {
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
        return
    }

    // TODO: Implement ListParts
    // For now, return NotImplemented
    WriteErrorResponse(w, ErrCodeNotImplemented, "/"+bucket+"/"+key)
}
```

## 受け入れ条件

### CRITICAL修正
- [ ] `GET /bucket` で `list-type` パラメータが検証される
- [ ] `list-type=2` の場合のみ ListObjectsV2 が呼ばれる
- [ ] `list-type` が空または `1` の場合は NotImplemented エラーを返す
- [ ] `uploadId`, `partNumber` が空文字列の場合にエラーを返す
- [ ] すべてのマルチパートアップロードハンドラーでパラメータ検証が行われる

### HIGH修正
- [ ] サポートされていないバケット操作のクエリパラメータで NotImplemented エラーを返す
- [ ] サポートされていないオブジェクト操作のクエリパラメータで NotImplemented エラーを返す
- [ ] `PUT /bucket/key?acl` などが PutObject として処理されない

### 全般
- [ ] すべての既存テストがパスする
- [ ] 新しいテストケースが追加される
- [ ] AWS SDKからの呼び出しが正しく動作する
- [ ] 適切なエラーメッセージが返される

## テスト

### 1. ユニットテスト (pkg/s3/handler_test.go)

```go
func TestListObjectsV2QueryParameterValidation(t *testing.T) {
    tests := []struct {
        name           string
        queryParams    string
        expectedStatus int
        expectedError  string
    }{
        {
            name:           "valid list-type=2",
            queryParams:    "list-type=2",
            expectedStatus: http.StatusOK,
        },
        {
            name:           "missing list-type parameter",
            queryParams:    "",
            expectedStatus: http.StatusNotImplemented,
            expectedError:  "NotImplemented",
        },
        {
            name:           "list-type=1",
            queryParams:    "list-type=1",
            expectedStatus: http.StatusNotImplemented,
            expectedError:  "NotImplemented",
        },
        {
            name:           "invalid list-type value",
            queryParams:    "list-type=3",
            expectedStatus: http.StatusBadRequest,
            expectedError:  "InvalidArgument",
        },
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            // Test implementation
        })
    }
}

func TestUnsupportedQueryParameters(t *testing.T) {
    tests := []struct {
        name           string
        path           string
        queryParams    string
        expectedStatus int
        expectedError  string
    }{
        {
            name:           "bucket acl query parameter",
            path:           "/test-bucket",
            queryParams:    "acl",
            expectedStatus: http.StatusNotImplemented,
            expectedError:  "NotImplemented",
        },
        {
            name:           "object tagging query parameter",
            path:           "/test-bucket/test-key",
            queryParams:    "tagging",
            expectedStatus: http.StatusNotImplemented,
            expectedError:  "NotImplemented",
        },
        {
            name:           "bucket versioning query parameter",
            path:           "/test-bucket",
            queryParams:    "versioning",
            expectedStatus: http.StatusNotImplemented,
            expectedError:  "NotImplemented",
        },
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            // Test implementation
        })
    }
}

func TestMultipartUploadParameterValidation(t *testing.T) {
    tests := []struct {
        name           string
        uploadID       string
        partNumber     string
        expectedStatus int
    }{
        {
            name:           "valid parameters",
            uploadID:       "valid-upload-id",
            partNumber:     "1",
            expectedStatus: http.StatusOK,
        },
        {
            name:           "empty uploadID",
            uploadID:       "",
            partNumber:     "1",
            expectedStatus: http.StatusBadRequest,
        },
        {
            name:           "empty partNumber",
            uploadID:       "valid-upload-id",
            partNumber:     "",
            expectedStatus: http.StatusBadRequest,
        },
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            // Test implementation
        })
    }
}
```

### 2. 統合テスト (pkg/integration/integration_test.go)

```go
func TestListObjectsV2ValidationIntegration(t *testing.T) {
    // Test that list-type=2 is required for ListObjectsV2

    // This should succeed
    _, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
        Bucket: aws.String("test-bucket"),
    })
    if err != nil {
        t.Fatalf("ListObjectsV2 should succeed: %v", err)
    }

    // Direct HTTP call without list-type should fail
    req, _ := http.NewRequest("GET", baseURL+"/test-bucket", nil)
    resp, err := http.DefaultClient.Do(req)
    if err != nil {
        t.Fatalf("HTTP request failed: %v", err)
    }
    defer resp.Body.Close()

    if resp.StatusCode != http.StatusNotImplemented {
        t.Errorf("Expected NotImplemented for GET without list-type, got %d", resp.StatusCode)
    }
}

func TestUnsupportedOperationsIntegration(t *testing.T) {
    // Test that unsupported operations return NotImplemented

    tests := []struct {
        name   string
        method string
        path   string
        query  string
    }{
        {
            name:   "GetBucketAcl",
            method: "GET",
            path:   "/test-bucket",
            query:  "acl",
        },
        {
            name:   "PutObjectAcl",
            method: "PUT",
            path:   "/test-bucket/test-key",
            query:  "acl",
        },
        {
            name:   "GetObjectTagging",
            method: "GET",
            path:   "/test-bucket/test-key",
            query:  "tagging",
        },
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            url := baseURL + tt.path + "?" + tt.query
            req, _ := http.NewRequest(tt.method, url, nil)
            resp, err := http.DefaultClient.Do(req)
            if err != nil {
                t.Fatalf("HTTP request failed: %v", err)
            }
            defer resp.Body.Close()

            if resp.StatusCode != http.StatusNotImplemented {
                t.Errorf("Expected NotImplemented, got %d", resp.StatusCode)
            }
        })
    }
}
```

### 3. マニュアルテスト

```bash
# 1. list-type検証のテスト
# 成功するべき
aws s3api list-objects-v2 --endpoint-url http://localhost:8080 --bucket test-bucket

# 失敗するべき（直接HTTPリクエスト）
curl -v http://localhost:8080/test-bucket
# Expected: 501 NotImplemented

# 2. サポートされていない操作のテスト
curl -v "http://localhost:8080/test-bucket?acl"
# Expected: 501 NotImplemented

curl -v "http://localhost:8080/test-bucket/test-key?tagging"
# Expected: 501 NotImplemented

# 3. マルチパートアップロードのパラメータ検証
# 空のuploadIdでリクエスト
curl -v -X PUT "http://localhost:8080/test-bucket/test-key?uploadId=&partNumber=1"
# Expected: 400 Bad Request
```

## 実装の優先順位

### フェーズ1: CRITICAL修正（即座に対応）
1. ListObjectsV2の `list-type=2` 検証
2. マルチパートアップロードのパラメータ空文字列検証

**理由**: S3仕様への準拠とバグ防止のため

**実装時間見積もり**: 2-3時間

### フェーズ2: HIGH修正（短期的に対応）
3. サポートされていないクエリパラメータの検出
4. 適切なエラーレスポンスの返却

**理由**: ユーザーエクスペリエンスの向上とAPI仕様の明確化

**実装時間見積もり**: 3-4時間

### フェーズ3: MEDIUM修正（中期的に対応）
5. AWS Chunked Encodingヘッダーの厳密な検証
6. `uploads` パラメータの値検証
7. ListParts操作のサポート

**理由**: より厳密な仕様準拠と機能拡張

**実装時間見積もり**: 4-6時間

### フェーズ4: LOW修正（将来的に検討）
8. Content-Typeの形式検証
9. その他の細かい検証

**理由**: 必須ではないが、品質向上のため

**実装時間見積もり**: 2-3時間

## 補足

### 後方互換性への影響

今回の変更により、一部の既存の動作が変わる可能性があります：

1. **ListObjectsV2の動作変更**:
   - 現在: `GET /bucket` でも動作する
   - 変更後: `GET /bucket?list-type=2` のみ動作
   - **影響**: AWS SDKは常に `list-type=2` を送信するため、SDKを使用している場合は影響なし
   - **リスク**: 直接HTTPリクエストを送信しているクライアントは修正が必要

2. **サポートされていないパラメータ**:
   - 現在: 無視される
   - 変更後: NotImplemented エラーを返す
   - **影響**: 誤ったパラメータを使用しているクライアントがエラーを受け取る
   - **リスク**: 低（誤ったパラメータは意図的な使用ではない可能性が高い）

### 段階的なロールアウト

後方互換性への懸念がある場合、以下のアプローチを検討：

1. **警告モード**: エラーを返す代わりにログに警告を出力し、既存の動作を継続
2. **設定オプション**: 厳密な検証を有効/無効にする設定を追加
3. **バージョニング**: API バージョンを導入し、新しいバージョンでのみ厳密な検証を行う

ただし、massive-storageは新しいプロジェクトのため、早期に仕様準拠を徹底する方が良いと考えられます。

### テストカバレッジの目標

- ユニットテスト: 新規追加コードの90%以上
- 統合テスト: すべての主要なエラーケースをカバー
- マニュアルテスト: AWS CLIとAWS SDKでの動作確認

### ドキュメント更新

以下のドキュメントを更新する必要があります：

1. API仕様ドキュメント（存在する場合）
2. README.md - サポートされている操作のリスト
3. CHANGELOG.md - 後方互換性のない変更の記載

## 参考資料

- [AWS S3 API Reference - ListObjectsV2](https://docs.aws.amazon.com/AmazonS3/latest/API/API_ListObjectsV2.html)
- [AWS S3 API Reference - ListObjects](https://docs.aws.amazon.com/AmazonS3/latest/API/API_ListObjects.html)
- [AWS S3 API Reference - Multipart Upload](https://docs.aws.amazon.com/AmazonS3/latest/API/API_Operations_Amazon_Simple_Storage_Service.html)
- [AWS S3 Error Responses](https://docs.aws.amazon.com/AmazonS3/latest/API/ErrorResponses.html)

## ステータス
Status: DONE
