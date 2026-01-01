# セキュリティ修正: 署名検証時のリソース枯渇脆弱性

## 背景/目的

セキュリティ監査で **Critical** レベルの脆弱性を検出。AWS Signature V4 検証処理において、`X-Amz-Content-Sha256` ヘッダーが欠落している場合、リクエストボディを無制限に `io.ReadAll` で読み込むため、メモリ枯渇による DoS 攻撃が可能。

認証処理は他のサイズチェックより前に実行されるため、攻撃者は巨大なリクエストボディを送信してサーバーリソースを枯渇させることができる。

## スコープ

- 対象:
  - `pkg/s3/auth.go:216` の `io.ReadAll` 呼び出し
  - `pkg/s3/handler.go:673` の CRC 検証時の `io.ReadAll`（既に Content-Length でチェック済みだが防衛的改善）

- 対象外:
  - テストコード内の `io.ReadAll`（テスト用データは制御済み）
  - 既存の認証ロジックの変更（署名検証アルゴリズムは維持）

## 変更内容

### 1. 署名検証時のリソース制限 (Critical)

**ファイル**: `pkg/s3/auth.go`

**現在のコード** (216行目付近):
```go
if r.Body != nil {
    bodyBytes, err := io.ReadAll(r.Body)  // ⚠️ 無制限
    if err != nil {
        return "", err
    }
    r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
    // ...
}
```

**修正後**:
```go
if r.Body != nil {
    // 署名検証のためのボディ読み込みは 10MB に制限
    // (S3 の通常リクエストではヘッダーで署名を送るため、この制限は防御的措置)
    const maxBodySizeForSignature = 10 * 1024 * 1024 // 10MB
    limitedReader := io.LimitReader(r.Body, maxBodySizeForSignature)
    bodyBytes, err := io.ReadAll(limitedReader)
    if err != nil {
        return "", err
    }
    r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
    // ...
}
```

### 2. CRC 検証時の防衛的改善 (Medium - Defense in Depth)

**ファイル**: `pkg/s3/handler.go`

**現在のコード** (673行目付近):
```go
// Read body into buffer
bodyBytes, err := io.ReadAll(r.Body)
```

**修正後**:
```go
// Read body into buffer with size limit (defense in depth)
limitedReader := io.LimitReader(r.Body, h.maxObjectSize)
bodyBytes, err := io.ReadAll(limitedReader)
```

## 受け入れ条件

- [x] `pkg/s3/auth.go` の `io.ReadAll` に `io.LimitReader` による制限を追加
- [x] `pkg/s3/handler.go` の CRC 検証時に `io.LimitReader` を追加
- [x] 既存のテストがすべて成功すること（`go test ./...`）
- [x] 統合テスト `pkg/integration/integration_test.go` が成功すること
- [x] 認証が有効な状態で、通常のリクエスト（10MB以下のボディ）が正常に動作すること
- [x] ビルドが成功すること（`go build ./...`）

## テスト

- [x] 既存の認証テスト (`pkg/s3/auth_test.go`) が成功すること
- [x] 既存のハンドラーテスト (`pkg/s3/handler_test.go`) が成功すること
- [x] 統合テスト全体が成功すること
- [x] リファクタリング: 制限値を定数として定義し、可読性を確保

## 補足

### 脆弱性の深刻度評価

**Critical** - この脆弱性は以下の条件で悪用可能:
1. 攻撃者が `X-Amz-Content-Sha256` ヘッダーを省略
2. 巨大なリクエストボディ（数GB）を送信
3. 認証処理が Content-Length チェックより先に実行される
4. サーバーメモリが枯渇し、DoS 状態になる

### 10MB 制限の根拠

AWS S3 の通常の API リクエストでは、`X-Amz-Content-Sha256` ヘッダーまたは `UNSIGNED-PAYLOAD` を使用するため、ボディ全体を読み込む必要があるのは例外的なケース。10MB は以下を考慮:
- S3 メタデータや小規模オブジェクトの範囲をカバー
- マルチパートアップロードの各パートは別の API で処理
- 通常のユースケースに影響を与えない

### その他のセキュリティチェック結果

以下の項目は**問題なし**と確認済み:
- ✅ Path Traversal 対策（`filepath.Abs` + prefix チェック）
- ✅ Timing Attack 対策（`subtle.ConstantTimeCompare` 使用）
- ✅ Input Validation（null bytes, control chars チェック）
- ✅ File Permissions（0700/0600 で作成）
- ✅ Authentication（デフォルトで有効、credentials 必須検証あり）
- ✅ Hardcoded Credentials なし（テストコードの example keys を除く）

## ステータス
Status: DONE
