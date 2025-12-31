# DeleteObjects API の実装

## 背景/目的
S3の DeleteObjects API は複数のオブジェクトを一度のリクエストで削除できる効率的な操作です。
現在の実装では単一オブジェクトの削除（DeleteObject）のみサポートしているため、大量のオブジェクトを削除する際に効率が悪くなります。
この機能を実装することで、AWS SDK や他のS3クライアントとの互換性を向上させ、バッチ削除のユースケースに対応します。

## スコープ
- 対象:
  - DeleteObjects API の実装（POST /{bucket}?delete）
  - XMLリクエスト/レスポンスの処理
  - Quietモードのサポート
  - エラーハンドリング（部分的な失敗への対応）
  - 統合テストの追加

- 対象外:
  - MFA Delete のサポート（将来的な拡張として検討）
  - バージョニングのサポート（現時点で未実装のため）
  - ストレージレイヤーでのトランザクション処理（各オブジェクトを個別に削除）

## DeleteObjects API の仕様

### リクエスト
- **メソッド**: POST
- **パス**: `/{bucket}?delete`
- **ボディ**: XML形式

```xml
<?xml version="1.0" encoding="UTF-8"?>
<Delete xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
    <Quiet>false</Quiet>  <!-- オプション: デフォルトはfalse -->
    <Object>
        <Key>object-key-1</Key>
        <VersionId>version-id</VersionId>  <!-- オプション: バージョニング使用時 -->
    </Object>
    <Object>
        <Key>object-key-2</Key>
    </Object>
    <!-- 最大1000オブジェクト -->
</Delete>
```

### レスポンス
- **ステータスコード**: 200 OK
- **ボディ**: XML形式

```xml
<?xml version="1.0" encoding="UTF-8"?>
<DeleteResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
    <Deleted>
        <Key>object-key-1</Key>
        <VersionId>version-id</VersionId>  <!-- オプション -->
        <DeleteMarker>true</DeleteMarker>  <!-- オプション -->
        <DeleteMarkerVersionId>version-id</DeleteMarkerVersionId>  <!-- オプション -->
    </Deleted>
    <Error>
        <Key>object-key-2</Key>
        <VersionId>version-id</VersionId>  <!-- オプション -->
        <Code>AccessDenied</Code>
        <Message>Access Denied</Message>
    </Error>
</DeleteResult>
```

**Quietモード**: `<Quiet>true</Quiet>` が指定された場合、レスポンスにはエラーが発生したオブジェクトのみを含む。

## 変更内容

### 1. XML型定義の追加 (pkg/s3/types.go)

```go
// DeleteRequest is the XML request for DeleteObjects
type DeleteRequest struct {
    XMLName xml.Name       `xml:"Delete"`
    Xmlns   string         `xml:"xmlns,attr,omitempty"`
    Quiet   bool           `xml:"Quiet"`
    Objects []ObjectToDelete `xml:"Object"`
}

// ObjectToDelete represents an object to delete in DeleteObjects request
type ObjectToDelete struct {
    Key       string `xml:"Key"`
    VersionId string `xml:"VersionId,omitempty"`
}

// DeleteResult is the XML response for DeleteObjects
type DeleteResult struct {
    XMLName xml.Name        `xml:"DeleteResult"`
    Xmlns   string          `xml:"xmlns,attr"`
    Deleted []DeletedObject `xml:"Deleted,omitempty"`
    Error   []DeleteError   `xml:"Error,omitempty"`
}

// DeletedObject represents a successfully deleted object
type DeletedObject struct {
    Key                   string `xml:"Key"`
    VersionId             string `xml:"VersionId,omitempty"`
    DeleteMarker          bool   `xml:"DeleteMarker,omitempty"`
    DeleteMarkerVersionId string `xml:"DeleteMarkerVersionId,omitempty"`
}

// DeleteError represents an error during deletion
type DeleteError struct {
    Key       string `xml:"Key"`
    VersionId string `xml:"VersionId,omitempty"`
    Code      string `xml:"Code"`
    Message   string `xml:"Message"`
}
```

### 2. ハンドラーの実装 (pkg/s3/handler.go)

#### 2.1 ルーティングの追加

`handleBucketOperation` 関数を修正して、`delete` クエリパラメータをチェック：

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

    switch r.Method {
    case http.MethodHead:
        // HeadBucket
        h.handleHeadBucket(w, r, bucket)
    case http.MethodGet:
        // ListObjectsV2
        h.handleListObjectsV2(w, r, bucket)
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

#### 2.2 handleDeleteObjects の実装

```go
// handleDeleteObjects handles POST /{bucket}?delete
func (h *Handler) handleDeleteObjects(w http.ResponseWriter, r *http.Request, bucket string) {
    // Check if bucket exists
    exists, err := h.storage.BucketExists(bucket)
    if err != nil {
        WriteErrorResponse(w, ErrCodeInternalError, "/"+bucket)
        return
    }
    if !exists {
        WriteErrorResponse(w, ErrCodeNoSuchBucket, "/"+bucket)
        return
    }

    // Parse XML request body
    var req DeleteRequest
    if err := xml.NewDecoder(r.Body).Decode(&req); err != nil {
        WriteErrorResponse(w, ErrCodeMalformedXML, "/"+bucket)
        return
    }

    // Validate request
    if len(req.Objects) == 0 {
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket)
        return
    }

    // AWS S3 limits to 1000 objects per request
    if len(req.Objects) > 1000 {
        WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket)
        return
    }

    // Process deletions
    var deleted []DeletedObject
    var errors []DeleteError

    for _, obj := range req.Objects {
        // Validate key
        if obj.Key == "" {
            errors = append(errors, DeleteError{
                Key:     obj.Key,
                Code:    "InvalidArgument",
                Message: "Object key cannot be empty",
            })
            continue
        }

        // Attempt to delete the object
        err := h.storage.DeleteObject(bucket, obj.Key)

        if err != nil {
            // Convert storage error to S3 error
            errCode := ConvertStorageError(err)

            // S3 spec: NoSuchKey is not an error in DeleteObjects
            // It's treated as a successful deletion
            if errCode.Code == "NoSuchKey" {
                deleted = append(deleted, DeletedObject{
                    Key:       obj.Key,
                    VersionId: obj.VersionId,
                })
            } else {
                errors = append(errors, DeleteError{
                    Key:       obj.Key,
                    VersionId: obj.VersionId,
                    Code:      errCode.Code,
                    Message:   errCode.Message,
                })
            }
        } else {
            // Successfully deleted
            deleted = append(deleted, DeletedObject{
                Key:       obj.Key,
                VersionId: obj.VersionId,
            })
        }
    }

    // Prepare response based on Quiet mode
    result := DeleteResult{
        Xmlns: "http://s3.amazonaws.com/doc/2006-03-01/",
    }

    if req.Quiet {
        // Quiet mode: only return errors
        result.Error = errors
    } else {
        // Verbose mode: return both deleted and errors
        result.Deleted = deleted
        result.Error = errors
    }

    // Return response
    w.Header().Set("Content-Type", "application/xml")
    w.WriteHeader(http.StatusOK)
    xml.NewEncoder(w).Encode(result)
}
```

### 3. エラーコードの追加 (pkg/s3/errors.go)

MalformedXML エラーコードが存在しない場合は追加：

```go
ErrCodeMalformedXML = S3ErrorCode{
    Code:       "MalformedXML",
    Message:    "The XML you provided was not well-formed or did not validate against our published schema",
    StatusCode: http.StatusBadRequest,
}
```

### 4. ストレージレイヤーの考慮事項

現在の `storage.DeleteObject` インターフェースは単一オブジェクトの削除のみサポートしています。
DeleteObjects の実装では、以下の2つのアプローチが考えられます：

#### アプローチA: 既存のDeleteObjectを繰り返し呼び出す（推奨）
- **利点**:
  - ストレージインターフェースの変更が不要
  - 実装が単純
  - 各削除操作が独立しているため、エラーハンドリングが容易
- **欠点**:
  - トランザクション性がない（部分的に失敗する可能性がある）
  - パフォーマンスが最適化されていない

#### アプローチB: バッチ削除メソッドをストレージインターフェースに追加
- **利点**:
  - ストレージバックエンドで最適化が可能
  - 将来的なトランザクション対応が容易
- **欠点**:
  - インターフェースの変更が必要
  - 全てのストレージ実装で対応が必要

**推奨**: まずはアプローチAで実装し、パフォーマンスが問題になった場合にアプローチBへ移行する。
S3の仕様では、DeleteObjectsはアトミックな操作を保証しないため、個別削除でも問題ない。

### 5. 認証とシグネチャ検証

DeleteObjects はPOSTリクエストであり、ボディを含むため、AWS Signature V4 検証では以下の点に注意：
- ボディのハッシュ値が署名に含まれる
- 既存の認証フローで対応可能（`ServeHTTP` で検証済み）

### 6. テストの追加

#### 6.1 ユニットテスト (pkg/s3/handler_test.go)

```go
func TestDeleteObjects(t *testing.T) {
    tests := []struct {
        name           string
        bucket         string
        requestBody    string
        setupObjects   []string
        expectedStatus int
        checkResponse  func(t *testing.T, body []byte)
    }{
        {
            name:   "delete multiple objects successfully",
            bucket: "test-bucket",
            requestBody: `<?xml version="1.0" encoding="UTF-8"?>
                <Delete>
                    <Quiet>false</Quiet>
                    <Object><Key>object1.txt</Key></Object>
                    <Object><Key>object2.txt</Key></Object>
                </Delete>`,
            setupObjects:   []string{"object1.txt", "object2.txt"},
            expectedStatus: http.StatusOK,
            checkResponse: func(t *testing.T, body []byte) {
                var result DeleteResult
                if err := xml.Unmarshal(body, &result); err != nil {
                    t.Fatalf("Failed to parse response: %v", err)
                }
                if len(result.Deleted) != 2 {
                    t.Errorf("Expected 2 deleted objects, got %d", len(result.Deleted))
                }
                if len(result.Error) != 0 {
                    t.Errorf("Expected 0 errors, got %d", len(result.Error))
                }
            },
        },
        {
            name:   "quiet mode - only errors returned",
            bucket: "test-bucket",
            requestBody: `<?xml version="1.0" encoding="UTF-8"?>
                <Delete>
                    <Quiet>true</Quiet>
                    <Object><Key>object1.txt</Key></Object>
                    <Object><Key>nonexistent.txt</Key></Object>
                </Delete>`,
            setupObjects:   []string{"object1.txt"},
            expectedStatus: http.StatusOK,
            checkResponse: func(t *testing.T, body []byte) {
                var result DeleteResult
                if err := xml.Unmarshal(body, &result); err != nil {
                    t.Fatalf("Failed to parse response: %v", err)
                }
                // In quiet mode, successful deletions are not returned
                if len(result.Deleted) != 0 {
                    t.Errorf("Expected 0 deleted in quiet mode, got %d", len(result.Deleted))
                }
            },
        },
        {
            name:   "delete non-existent object - treated as success",
            bucket: "test-bucket",
            requestBody: `<?xml version="1.0" encoding="UTF-8"?>
                <Delete>
                    <Object><Key>nonexistent.txt</Key></Object>
                </Delete>`,
            setupObjects:   []string{},
            expectedStatus: http.StatusOK,
            checkResponse: func(t *testing.T, body []byte) {
                var result DeleteResult
                if err := xml.Unmarshal(body, &result); err != nil {
                    t.Fatalf("Failed to parse response: %v", err)
                }
                if len(result.Deleted) != 1 {
                    t.Errorf("Expected 1 deleted (NoSuchKey is success), got %d", len(result.Deleted))
                }
            },
        },
        {
            name:   "bucket does not exist",
            bucket: "nonexistent-bucket",
            requestBody: `<?xml version="1.0" encoding="UTF-8"?>
                <Delete>
                    <Object><Key>object.txt</Key></Object>
                </Delete>`,
            setupObjects:   []string{},
            expectedStatus: http.StatusNotFound,
        },
        {
            name:   "empty object list",
            bucket: "test-bucket",
            requestBody: `<?xml version="1.0" encoding="UTF-8"?>
                <Delete></Delete>`,
            expectedStatus: http.StatusBadRequest,
        },
        {
            name:   "malformed XML",
            bucket: "test-bucket",
            requestBody: `<Delete><Object><Key>test</Key></Delete>`,
            expectedStatus: http.StatusBadRequest,
        },
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            // Test implementation here
        })
    }
}
```

#### 6.2 統合テスト (pkg/integration/integration_test.go)

```go
func TestDeleteObjectsIntegration(t *testing.T) {
    // Setup: Create bucket and upload test objects
    bucket := "delete-objects-test"

    // Test: DeleteObjects with multiple objects
    deleteInput := &s3.DeleteObjectsInput{
        Bucket: aws.String(bucket),
        Delete: &types.Delete{
            Objects: []types.ObjectIdentifier{
                {Key: aws.String("object1.txt")},
                {Key: aws.String("object2.txt")},
                {Key: aws.String("object3.txt")},
            },
            Quiet: aws.Bool(false),
        },
    }

    result, err := client.DeleteObjects(ctx, deleteInput)
    if err != nil {
        t.Fatalf("DeleteObjects failed: %v", err)
    }

    // Verify: Check that all objects were deleted
    if len(result.Deleted) != 3 {
        t.Errorf("Expected 3 deleted objects, got %d", len(result.Deleted))
    }

    // Test: Quiet mode
    deleteQuietInput := &s3.DeleteObjectsInput{
        Bucket: aws.String(bucket),
        Delete: &types.Delete{
            Objects: []types.ObjectIdentifier{
                {Key: aws.String("object4.txt")},
            },
            Quiet: aws.Bool(true),
        },
    }

    quietResult, err := client.DeleteObjects(ctx, deleteQuietInput)
    if err != nil {
        t.Fatalf("DeleteObjects (quiet) failed: %v", err)
    }

    if len(quietResult.Deleted) != 0 {
        t.Errorf("Expected 0 deleted in quiet mode, got %d", len(quietResult.Deleted))
    }
}
```

## 受け入れ条件
- [ ] DeleteObjects API が実装され、POST /{bucket}?delete でアクセス可能
- [ ] XMLリクエストを正しくパースできる
- [ ] 最大1000オブジェクトの削除をサポート
- [ ] Quietモードが正しく動作する（成功したオブジェクトを返さない）
- [ ] NoSuchKeyエラーを成功として扱う（S3の仕様に準拠）
- [ ] 認証が有効な場合、Signature V4検証が動作する
- [ ] エラーハンドリングが適切に動作する（バケット不存在、不正なXMLなど）
- [ ] ユニットテストが追加され、すべてパスする
- [ ] 統合テストが追加され、AWS SDKからの呼び出しが成功する
- [ ] 既存のテストがすべてパスする

## テスト
- [ ] ユニットテスト: pkg/s3/handler_test.go に TestDeleteObjects を追加
- [ ] 統合テスト: pkg/integration/integration_test.go に TestDeleteObjectsIntegration を追加
- [ ] マニュアルテスト: AWS CLI で `aws s3api delete-objects` を実行して動作確認

### マニュアルテストコマンド例
```bash
# 複数オブジェクトの削除
aws s3api delete-objects \
  --endpoint-url http://localhost:8080 \
  --bucket test-bucket \
  --delete '{"Objects":[{"Key":"object1.txt"},{"Key":"object2.txt"}],"Quiet":false}'

# Quietモード
aws s3api delete-objects \
  --endpoint-url http://localhost:8080 \
  --bucket test-bucket \
  --delete '{"Objects":[{"Key":"object3.txt"}],"Quiet":true}'
```

## 補足

### パフォーマンスの考慮
- 現在の実装では、各オブジェクトを順次削除します
- 将来的には、並列削除やバッチ処理による最適化を検討できます
- ストレージバックエンド（ローカルFS、S3など）によって最適化の余地があります

### エラーハンドリングの方針
- S3の仕様では、DeleteObjectsは「ベストエフォート」操作です
- 一部のオブジェクト削除が失敗しても、他のオブジェクトは削除されます
- NoSuchKeyエラーは成功として扱われます（冪等性の確保）
- バケットが存在しない場合は、全体がエラーとなります

### セキュリティの考慮
- 既存の認証・認可メカニズムを使用
- XMLインジェクション攻撃への対策（Goの標準xml.Decoderが対策済み）
- リクエストサイズの制限（1000オブジェクト）

### 将来の拡張
1. **バージョニング対応**: 現在はバージョニング未実装のため、VersionIdは無視
2. **Delete Markers**: バージョニング実装後に対応
3. **MFA Delete**: セキュリティ強化として将来的に検討
4. **バッチ削除の最適化**: ストレージレイヤーでのバッチ処理対応
5. **非同期削除**: 大量削除時のタイムアウト対策

## 参考資料
- [AWS S3 API Reference - DeleteObjects](https://docs.aws.amazon.com/AmazonS3/latest/API/API_DeleteObjects.html)
- [AWS SDK for Go V2 - DeleteObjects](https://pkg.go.dev/github.com/aws/aws-sdk-go-v2/service/s3#Client.DeleteObjects)

## ステータス
Status: TODO
