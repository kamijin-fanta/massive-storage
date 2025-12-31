# ListObjectsV2 のページネーション改善

## 背景/目的
現在の ListObjectsV2 実装では、バケット内のすべてのオブジェクトをメモリに読み込んでから、
ページネーション処理を行っています（pkg/s3/handler.go および pkg/storage/localfs.go）。

この方式には以下の問題があります：
- 大規模バケット（数万〜数百万オブジェクト）でメモリ使用量が膨大になる
- リスト取得のレスポンスタイムが遅い（全オブジェクトのスキャンが必要）
- スケーラビリティの欠如

本 issue では、ストレージレイヤーでのページネーション最適化により、
大規模バケットでも効率的に動作するように改善します。

## スコープ
- 対象:
  - ストレージレイヤーでの遅延読み込み（Lazy Loading）
  - ファイルシステムの効率的なスキャン
  - メモリ使用量の削減
  - continuation-token の効率的な実装
  - prefix フィルタリングの最適化
  - パフォーマンステストの追加

- 対象外:
  - インデックスやデータベースの導入（将来の拡張として検討）
  - キャッシング機能（別 issue で対応）

## 現在の実装の問題点

### 現在の LocalFS.ListObjects の動作
```go
// 現在: すべてのオブジェクトをメモリに読み込む
func (fs *LocalFS) ListObjects(bucket, prefix, marker string, maxKeys int) ([]ObjectInfo, bool, error) {
    // 1. バケット全体を os.ReadDir でスキャン
    entries, err := os.ReadDir(bucketPath)

    // 2. すべてのオブジェクトを ObjectInfo に変換
    var allObjects []ObjectInfo
    for _, entry := range entries {
        // メタデータを読み込み
        allObjects = append(allObjects, info)
    }

    // 3. ソートとフィルタリング
    sort.Slice(allObjects, ...)

    // 4. ページネーション（メモリ上で処理）
    return allObjects[start:end], isTruncated, nil
}
```

**問題**:
- バケットに 100,000 オブジェクトがある場合、maxKeys=1000 でも全オブジェクトをスキャン
- メモリ使用量: O(全オブジェクト数)
- 時間計算量: O(全オブジェクト数 * log(全オブジェクト数))

## 改善方針

### 1. ストリーミング方式のスキャン
ファイルシステムを順次スキャンし、必要な maxKeys 個のみをメモリに保持します。

### 2. continuation-token の効率的な実装
continuation-token にはエンコードされた「次のキー名」を含め、スキャンの開始位置を特定します。

### 3. prefix フィルタリングの最適化
プレフィックスが指定されている場合、ディレクトリ構造を利用して効率的にスキャンします。

## 変更内容

### 1. 効率的な ListObjects の実装 (pkg/storage/localfs.go)

```go
// ListObjects lists objects in a bucket with optimized pagination
func (fs *LocalFS) ListObjects(bucket, prefix, startAfter string, maxKeys int) ([]ObjectInfo, bool, error) {
    if err := fs.validateBucketName(bucket); err != nil {
        return nil, false, err
    }

    bucketPath := filepath.Join(fs.dataDir, bucket)
    if _, err := os.Stat(bucketPath); os.IsNotExist(err) {
        return nil, false, ErrNoSuchBucket
    }

    var objects []ObjectInfo
    isTruncated := false

    // プレフィックスがある場合、そのディレクトリから開始
    searchRoot := bucketPath
    if prefix != "" {
        // プレフィックスの共通ディレクトリ部分を取得
        prefixDir := filepath.Dir(prefix)
        if prefixDir != "." {
            searchRoot = filepath.Join(bucketPath, prefixDir)
        }
    }

    // ファイルシステムをウォーク（遅延読み込み）
    err := filepath.WalkDir(searchRoot, func(path string, d fs.DirEntry, err error) error {
        if err != nil {
            return nil // エラーは無視して継続
        }

        // ディレクトリはスキップ
        if d.IsDir() {
            return nil
        }

        // 内部ファイル（.meta, .multipart など）はスキップ
        if strings.HasPrefix(d.Name(), ".") {
            return nil
        }

        // 相対パスを取得（オブジェクトキー）
        relPath, err := filepath.Rel(bucketPath, path)
        if err != nil {
            return nil
        }

        // プレフィックスフィルタリング
        if prefix != "" && !strings.HasPrefix(relPath, prefix) {
            return nil
        }

        // startAfter フィルタリング
        if startAfter != "" && relPath <= startAfter {
            return nil
        }

        // メタデータを読み込み
        info, err := fs.getObjectInfo(bucket, relPath)
        if err != nil {
            return nil // エラーは無視
        }

        objects = append(objects, *info)

        // maxKeys に達したら終了
        if len(objects) >= maxKeys {
            isTruncated = true
            return filepath.SkipAll // WalkDir を中断
        }

        return nil
    })

    if err != nil && err != filepath.SkipAll {
        return nil, false, err
    }

    // オブジェクトをキー名でソート（WalkDir の順序は保証されない）
    sort.Slice(objects, func(i, j int) bool {
        return objects[i].Key < objects[j].Key
    })

    return objects, isTruncated, nil
}

// getObjectInfo は単一オブジェクトのメタデータを取得（ヘルパー関数）
func (fs *LocalFS) getObjectInfo(bucket, key string) (*ObjectInfo, error) {
    objectPath := filepath.Join(fs.dataDir, bucket, key)
    stat, err := os.Stat(objectPath)
    if err != nil {
        return nil, err
    }

    info := &ObjectInfo{
        Key:          key,
        Size:         stat.Size(),
        LastModified: stat.ModTime(),
    }

    // メタデータファイルを読み込み
    metaPath := objectPath + ".meta"
    if metaData, err := os.ReadFile(metaPath); err == nil {
        var meta struct {
            ContentType string `json:"content_type"`
            ETag        string `json:"etag"`
        }
        if err := json.Unmarshal(metaData, &meta); err == nil {
            info.ContentType = meta.ContentType
            info.ETag = meta.ETag
        }
    }

    return info, nil
}
```

### 2. continuation-token の改善 (pkg/s3/handler.go)

```go
// handleListObjectsV2 handles GET /{bucket}?list-type=2
func (h *Handler) handleListObjectsV2(w http.ResponseWriter, r *http.Request, bucket string) {
    query := r.URL.Query()

    // パラメータの取得
    prefix := query.Get("prefix")
    continuationToken := query.Get("continuation-token")
    maxKeys := 1000

    if maxKeysStr := query.Get("max-keys"); maxKeysStr != "" {
        if parsed, err := strconv.Atoi(maxKeysStr); err == nil && parsed > 0 {
            maxKeys = parsed
            if maxKeys > 1000 {
                maxKeys = 1000
            }
        }
    }

    // continuation-token をデコード（Base64）
    startAfter := query.Get("start-after")
    if continuationToken != "" {
        decoded, err := base64.StdEncoding.DecodeString(continuationToken)
        if err != nil {
            WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket)
            return
        }
        startAfter = string(decoded)
    }

    // ストレージからオブジェクトを取得（最適化されたバージョン）
    objects, isTruncated, err := h.storage.ListObjects(bucket, prefix, startAfter, maxKeys)
    if err != nil {
        errCode := ConvertStorageError(err)
        WriteErrorResponse(w, errCode, "/"+bucket)
        return
    }

    // レスポンスの構築
    result := ListBucketResult{
        Xmlns:       "http://s3.amazonaws.com/doc/2006-03-01/",
        Name:        bucket,
        Prefix:      prefix,
        MaxKeys:     maxKeys,
        KeyCount:    len(objects),
        IsTruncated: isTruncated,
        Contents:    make([]Object, len(objects)),
    }

    if startAfter != "" {
        result.StartAfter = startAfter
    }

    // オブジェクトリストを変換
    for i, obj := range objects {
        result.Contents[i] = Object{
            Key:          obj.Key,
            LastModified: obj.LastModified.UTC().Format(time.RFC3339),
            ETag:         obj.ETag,
            Size:         obj.Size,
            StorageClass: "STANDARD",
        }
    }

    // NextContinuationToken の生成
    if isTruncated && len(objects) > 0 {
        lastKey := objects[len(objects)-1].Key
        result.NextContinuationToken = base64.StdEncoding.EncodeToString([]byte(lastKey))
    }

    // XML レスポンスを返す
    w.Header().Set("Content-Type", "application/xml")
    w.WriteHeader(http.StatusOK)
    xml.NewEncoder(w).Encode(result)
}
```

### 3. プレフィックス最適化の高度化

プレフィックスが「ディレクトリ」を示す場合（例: `logs/2024/`）、
そのディレクトリから直接スキャンを開始します。

```go
// WalkDir の代わりに、プレフィックスディレクトリから開始
func (fs *LocalFS) ListObjectsOptimized(bucket, prefix, startAfter string, maxKeys int) ([]ObjectInfo, bool, error) {
    // プレフィックスから検索開始ディレクトリを決定
    searchRoot := filepath.Join(fs.dataDir, bucket)

    if prefix != "" {
        // プレフィックスが "logs/2024/" の場合、そのディレクトリから開始
        prefixPath := filepath.Join(fs.dataDir, bucket, prefix)
        if info, err := os.Stat(prefixPath); err == nil && info.IsDir() {
            searchRoot = prefixPath
        }
    }

    // ...（上記の WalkDir ロジック）
}
```

## 受け入れ条件
- [ ] ListObjectsV2 がストリーミング方式でオブジェクトをスキャンする
- [ ] maxKeys 個のオブジェクトのみをメモリに保持する
- [ ] 大規模バケット（10万オブジェクト以上）でメモリ使用量が一定である
- [ ] continuation-token が効率的に動作する
- [ ] prefix フィルタリングが最適化されている
- [ ] 既存の ListObjectsV2 の動作が変わらない（後方互換性）
- [ ] パフォーマンステストが追加され、改善が確認される
- [ ] ユニットテストがすべてパスする
- [ ] 統合テストがすべてパスする

## テスト
- [ ] パフォーマンステスト: 10万オブジェクトのバケットでのリスト取得
- [ ] パフォーマンステスト: メモリ使用量の測定
- [ ] ユニットテスト: continuation-token の動作確認
- [ ] ユニットテスト: prefix フィルタリングの動作確認
- [ ] 統合テスト: AWS SDK での大規模リスト取得

### パフォーマンステストケース
1. 10,000 オブジェクトのバケット: maxKeys=1000 でのリスト取得時間
2. 100,000 オブジェクトのバケット: maxKeys=1000 でのリスト取得時間
3. メモリ使用量: 100,000 オブジェクトのバケットでのメモリプロファイル
4. プレフィックス検索: 深いディレクトリ構造でのフィルタリング性能

### 期待される改善
- **メモリ使用量**: O(全オブジェクト数) → O(maxKeys)
- **初回応答時間**: 全スキャン → maxKeys 個見つかるまでのスキャン
- **大規模バケット対応**: 数百万オブジェクトでも安定動作

## 補足

### ファイルシステムの制限
- `filepath.WalkDir` は効率的だが、巨大なディレクトリ構造では依然として遅い可能性
- 将来的には、専用のインデックス（SQLite, LevelDB など）を検討

### トレードオフ
- **メリット**: メモリ使用量の大幅削減、大規模バケット対応
- **デメリット**: ソートが必要な場合、一部のオブジェクトを見逃す可能性（WalkDir の順序）
- **対策**: ソートは必須だが、maxKeys 個のみのソートなので影響は限定的

### 将来の拡張
1. **インデックス化**: SQLite や LevelDB でオブジェクトメタデータを保存
2. **キャッシング**: 頻繁にアクセスされるバケットのリストをキャッシュ
3. **並列スキャン**: 複数のゴルーチンで並列にスキャン
4. **ディレクトリ分割**: オブジェクト数が多い場合、ハッシュベースでディレクトリ分割

## パフォーマンステストの追加

```go
// pkg/storage/localfs_bench_test.go
func BenchmarkListObjects_SmallBucket(b *testing.B) {
    // 1,000 オブジェクトのベンチマーク
}

func BenchmarkListObjects_MediumBucket(b *testing.B) {
    // 10,000 オブジェクトのベンチマーク
}

func BenchmarkListObjects_LargeBucket(b *testing.B) {
    // 100,000 オブジェクトのベンチマーク
}

func TestMemoryUsage_LargeBucket(t *testing.T) {
    // メモリプロファイリング
    runtime.MemStats を使用してメモリ使用量を測定
}
```

## ステータス
Status: TODO
