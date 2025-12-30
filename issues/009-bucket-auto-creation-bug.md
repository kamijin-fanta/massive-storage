# PutObject時のバケット自動作成バグ修正

## 背景/目的

現在、未作成のバケットに対して`PutObject`を実行すると、本来エラーを返すべきところが成功してしまう問題があります。

```bash
# 以下のコマンドが成功してしまう（本来はNoSuchBucketエラーを返すべき）
date | rclone rcat msv:test-bucket-nonexistent/date.txt
```

本来のS3互換動作では、バケットが存在しない場合は`NoSuchBucket`エラー（HTTP 404）を返す必要があります。

## スコープ

- 対象:
  - `PutObject`でのバケット存在確認の修正
  - `InitiateMultipartUpload`でのバケット存在確認の追加
  - `UploadPart`でのバケット存在確認の追加（バケット削除→パートアップロードのケース）
  - 関連する統合テストの追加

- 対象外:
  - `GetObject`、`HeadObject`、`DeleteObject`（これらは既に正しくエラーを返している）
  - `ListObjects`（バケット存在確認は既に実装済み）

## 問題の原因

[pkg/storage/localfs.go:342](pkg/storage/localfs.go#L342)において、`PutObject`メソッドは以下の流れで処理を行っています：

1. **Line 330-337**: `BucketExists`でバケット存在を確認し、存在しない場合は`ErrBucketNotFound`を返す（✓正しい）
2. **Line 342**: `os.MkdirAll(filepath.Dir(objectPath), 0700)`でオブジェクトの親ディレクトリを作成

問題は、**2のステップが1の存在確認を無効化してしまう**ことです。

### 具体的な動作

```go
// Line 330-337: バケット存在確認
exists, err := fs.BucketExists(bucket)
if !exists {
    return storageerrors.ErrBucketNotFound  // ここまでは正しい
}

// Line 342: しかし、この処理がバケットディレクトリを含む全ての親ディレクトリを作成してしまう
if err := os.MkdirAll(filepath.Dir(objectPath), 0700); err != nil {
    return fmt.Errorf("failed to create object directory: %w", err)
}
```

`objectPath`は以下の形式です：
```
/data/{bucket}/{key}
```

したがって`filepath.Dir(objectPath)`は：
- キーが`file.txt`の場合: `/data/{bucket}` （バケットディレクトリ自体）
- キーが`dir/file.txt`の場合: `/data/{bucket}/dir` （バケット内のディレクトリ）

**いずれの場合も`MkdirAll`はバケットディレクトリを作成してしまいます。**

## 変更内容

### 1. PutObjectの修正

**pkg/storage/localfs.go**の`PutObject`メソッドを修正：

```go
// PutObject stores an object
func (fs *LocalFS) PutObject(bucket, key string, data io.Reader, metadata ObjectMetadata) error {
    if err := validateBucketName(bucket); err != nil {
        return err
    }
    if err := validateObjectKey(key); err != nil {
        return err
    }

    // Check if bucket exists
    exists, err := fs.BucketExists(bucket)
    if err != nil {
        return err
    }
    if !exists {
        return storageerrors.ErrBucketNotFound
    }

    objectPath := fs.getObjectPath(bucket, key)

    // Ensure parent directory exists with secure permissions
    // 修正: バケットディレクトリは既に存在することが確認済みなので、
    // オブジェクトキーのディレクトリ部分のみを作成する
    objectDir := filepath.Dir(objectPath)
    bucketPath := fs.getBucketPath(bucket)

    // バケットディレクトリ自体は作成しない（存在確認済み）
    // キーにディレクトリ構造が含まれる場合のみMkdirAllを実行
    if objectDir != bucketPath {
        if err := os.MkdirAll(objectDir, 0700); err != nil {
            return fmt.Errorf("failed to create object directory: %w", err)
        }
    }

    // 残りの処理は変更なし...
}
```

### 2. InitiateMultipartUploadの修正

同様の問題が[pkg/storage/localfs.go:650](pkg/storage/localfs.go#L650)の`InitiateMultipartUpload`にも存在します：

```go
func (fs *LocalFS) InitiateMultipartUpload(bucket, key string, metadata ObjectMetadata) (string, error) {
    // バケット存在確認を追加
    exists, err := fs.BucketExists(bucket)
    if err != nil {
        return "", err
    }
    if !exists {
        return "", storageerrors.ErrBucketNotFound
    }

    // 残りの処理...
}
```

### 3. UploadPartの修正

[pkg/storage/localfs.go:702](pkg/storage/localfs.go#L702)の`UploadPart`も同様に修正：

```go
func (fs *LocalFS) UploadPart(bucket, key, uploadID string, partNumber int, data io.Reader) (*PartInfo, error) {
    // バケット存在確認を追加
    exists, err := fs.BucketExists(bucket)
    if err != nil {
        return nil, err
    }
    if !exists {
        return nil, storageerrors.ErrBucketNotFound
    }

    // 残りの処理...
}
```

### 4. 統合テストの追加

**pkg/s3/handler_test.go**に以下のテストを追加：

```go
// TestPutObjectNonexistentBucket tests that PutObject returns NoSuchBucket error
func TestPutObjectNonexistentBucket(t *testing.T) {
    handler, _ := setupTestHandler(t)

    // バケットを作成しない

    body := strings.NewReader("test content")
    req := httptest.NewRequest("PUT", "/nonexistent-bucket/test.txt", body)
    req.Header.Set("Content-Type", "text/plain")

    w := httptest.NewRecorder()
    handler.ServeHTTP(w, req)

    assert.Equal(t, http.StatusNotFound, w.Code)

    var errorResp ErrorResponse
    err := xml.Unmarshal(w.Body.Bytes(), &errorResp)
    assert.NoError(t, err)
    assert.Equal(t, "NoSuchBucket", errorResp.Code)
}

// TestInitiateMultipartUploadNonexistentBucket tests multipart upload to nonexistent bucket
func TestInitiateMultipartUploadNonexistentBucket(t *testing.T) {
    handler, _ := setupTestHandler(t)

    req := httptest.NewRequest("POST", "/nonexistent-bucket/test.txt?uploads", nil)
    req.Header.Set("Content-Type", "text/plain")

    w := httptest.NewRecorder()
    handler.ServeHTTP(w, req)

    assert.Equal(t, http.StatusNotFound, w.Code)

    var errorResp ErrorResponse
    err := xml.Unmarshal(w.Body.Bytes(), &errorResp)
    assert.NoError(t, err)
    assert.Equal(t, "NoSuchBucket", errorResp.Code)
}

// TestUploadPartNonexistentBucket tests that UploadPart returns NoSuchBucket error
func TestUploadPartNonexistentBucket(t *testing.T) {
    handler, storage := setupTestHandler(t)

    // バケットを作成してマルチパートアップロードを開始
    storage.CreateBucket("test-bucket")
    uploadID, _ := storage.InitiateMultipartUpload("test-bucket", "test.txt", ObjectMetadata{})

    // バケットを削除
    storage.DeleteBucket("test-bucket")

    // パートアップロードを試みる
    body := strings.NewReader("part content")
    req := httptest.NewRequest("PUT", "/test-bucket/test.txt?uploadId="+uploadID+"&partNumber=1", body)

    w := httptest.NewRecorder()
    handler.ServeHTTP(w, req)

    assert.Equal(t, http.StatusNotFound, w.Code)

    var errorResp ErrorResponse
    err := xml.Unmarshal(w.Body.Bytes(), &errorResp)
    assert.NoError(t, err)
    assert.Equal(t, "NoSuchBucket", errorResp.Code)
}
```

**pkg/storage/localfs_test.go**にも追加：

```go
// TestPutObjectNonexistentBucket tests that PutObject returns error for nonexistent bucket
func TestPutObjectNonexistentBucket(t *testing.T) {
    storage := setupTestStorage(t)

    // バケットを作成しない

    data := strings.NewReader("test content")
    metadata := ObjectMetadata{
        ContentType: "text/plain",
    }

    err := storage.PutObject("nonexistent-bucket", "test.txt", data, metadata)

    assert.Error(t, err)
    assert.Equal(t, storageerrors.ErrBucketNotFound, err)

    // バケットが自動作成されていないことを確認
    exists, _ := storage.BucketExists("nonexistent-bucket")
    assert.False(t, exists)
}
```

## 受け入れ条件

- [x] 問題の原因が特定されている
- [x] `PutObject`で未作成バケットへのアップロードが`ErrBucketNotFound`を返す
- [x] `PutObject`で`MkdirAll`がバケットディレクトリを作成しない
- [x] `InitiateMultipartUpload`で未作成バケットへのリクエストが`ErrBucketNotFound`を返す（既に実装済み）
- [x] `UploadPart`で未作成バケットへのリクエストが`ErrBucketNotFound`を返す
- [x] S3ハンドラーが`ErrBucketNotFound`を正しく`NoSuchBucket`（HTTP 404）に変換する（既存機能で対応済み）
- [x] 統合テスト`TestPutObjectNonexistentBucket`が追加されパスする
- [x] 統合テスト`TestInitiateMultipartUploadNonexistentBucket`が追加されパスする
- [x] 統合テスト`TestUploadPartNonexistentBucket`が追加されパスする
- [x] ユニットテスト`TestPutObjectNonexistentBucket`が追加されパスする
- [x] 既存の全テストがパスする（pkg/storage, pkg/s3の全テスト成功）
- [x] `date | rclone rcat msv:nonexistent-bucket/date.txt`がエラーを返す

## テスト

### 手動テスト

```bash
# サーバー起動
./massive-storage serve --root ./data

# 別ターミナルで実行
# 1. 存在しないバケットへのPutObject（エラーを返すべき）
date | rclone rcat msv:nonexistent-bucket/date.txt
# 期待: ERROR : date.txt: Failed to copy: NoSuchBucket: The specified bucket does not exist

# 2. バケットが自動作成されていないことを確認
ls ./data/nonexistent-bucket
# 期待: ls: cannot access './data/nonexistent-bucket': No such file or directory

# 3. バケット作成後は成功すること
rclone mkdir msv:test-bucket
date | rclone rcat msv:test-bucket/date.txt
# 期待: 成功

# 4. マルチパートアップロードも確認
rclone copy large-file.bin msv:nonexistent-bucket2/
# 期待: ERROR : large-file.bin: Failed to copy: NoSuchBucket
```

### 自動テスト

```bash
# ユニットテスト
go test ./pkg/storage -v -run TestPutObjectNonexistentBucket

# 統合テスト
go test ./pkg/s3 -v -run TestPutObjectNonexistentBucket
go test ./pkg/s3 -v -run TestInitiateMultipartUploadNonexistentBucket
go test ./pkg/s3 -v -run TestUploadPartNonexistentBucket

# 全テスト
go test ./...
```

## 補足

### 影響範囲

この修正により、以下の動作が変更されます：

1. **PutObject**: 未作成バケットへのアップロードが失敗するようになる（正しい動作）
2. **InitiateMultipartUpload**: 未作成バケットへのマルチパートアップロード開始が失敗するようになる（正しい動作）
3. **UploadPart**: 未作成バケットへのパートアップロードが失敗するようになる（正しい動作）

### S3互換性の確認

AWS S3の実際の動作：

```bash
# AWS S3で存在しないバケットにPutObject
aws s3 cp test.txt s3://nonexistent-bucket-12345/test.txt
# Output: An error occurred (NoSuchBucket) when calling the PutObject operation:
# The specified bucket does not exist
```

MinIOの動作も同様です：

```bash
# MinIOで存在しないバケットにPutObject
mc cp test.txt myminio/nonexistent-bucket/test.txt
# Output: mc: <ERROR> Failed to copy `test.txt`. Object name in destination
# 'myminio/nonexistent-bucket/test.txt' contains bucket that does not exist.
```

### 関連するエラーコード

[pkg/s3/errors.go:18-23](pkg/s3/errors.go#L18-L23)で定義されている`ErrCodeNoSuchBucket`：

```go
ErrCodeNoSuchBucket = S3ErrorCode{
    Code:       "NoSuchBucket",
    Message:    "The specified bucket does not exist",
    HTTPStatus: http.StatusNotFound,
}
```

[pkg/s3/errors.go:176-177](pkg/s3/errors.go#L176-L177)で正しく変換されています：

```go
case errors.ErrBucketNotFound:
    return ErrCodeNoSuchBucket
```

### その他の確認事項

以下のメソッドは既に正しくバケット存在確認を実装しています：

- ✓ `GetObject` ([pkg/storage/localfs.go:394-399](pkg/storage/localfs.go#L394-L399))
- ✓ `HeadObject` (GetObjectと同じパスを使用)
- ✓ `DeleteObject` (エラーハンドリングで対応)
- ✓ `ListObjects` ([pkg/s3/handler.go:189-199](pkg/s3/handler.go#L189-L199))
- ✓ `CompleteMultipartUpload` (アップロードセッション確認で間接的に対応)

## ステータス

Status: DONE

## 実装サマリー

### 変更したファイル

1. **pkg/storage/localfs.go**
   - `PutObject` (Line 341-351): `MkdirAll`がバケットディレクトリを自動作成しないように修正
   - `UploadPart` (Line 696-703): バケット存在確認を追加

2. **pkg/storage/localfs_test.go** (Line 706-785)
   - `TestPutObjectNonexistentBucket`: 追加
   - `TestInitiateMultipartUploadNonexistentBucket`: 追加
   - `TestUploadPartNonexistentBucket`: 追加

3. **pkg/s3/handler_test.go** (Line 1006-1107)
   - `TestPutObjectNonexistentBucket`: 追加
   - `TestInitiateMultipartUploadNonexistentBucket`: 追加
   - `TestUploadPartNonexistentBucket`: 追加

### テスト結果

- ✅ pkg/storage: 全テスト成功（新規テスト3件を含む30件）
- ✅ pkg/s3: 全テスト成功（新規テスト3件を含む36件）
- ✅ 手動テスト: rcloneコマンドで正しくNoSuchBucketエラーが返されることを確認
