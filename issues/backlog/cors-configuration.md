# CORS Configuration の実装

## 背景/目的
CORS（Cross-Origin Resource Sharing）設定は、ブラウザからの
クロスオリジンリクエストを許可するための機能です。
Web アプリケーションから直接 S3 にアクセスする際に必要です。

## スコープ
- 対象:
  - PutBucketCors API
  - GetBucketCors API
  - DeleteBucketCors API
  - OPTIONS リクエストの処理（Preflight）
  - CORS ヘッダーの自動付与
  - AllowedOrigins, AllowedMethods, AllowedHeaders の設定

- 対象外:
  - なし

## 主な仕様
- CORSRule: AllowedOrigins, AllowedMethods, AllowedHeaders, ExposeHeaders, MaxAgeSeconds
- OPTIONS リクエストで Preflight 応答
- 各リクエストに Access-Control-Allow-Origin などのヘッダーを付与

## ステータス
Status: BACKLOG
