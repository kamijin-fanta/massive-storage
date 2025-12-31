# Prometheus Metrics の実装

## 背景/目的
Prometheus メトリクスを公開することで、サーバーの監視と運用を効率化します。
リクエスト数、レスポンスタイム、エラー率、ストレージ使用量などのメトリクスを提供します。

## スコープ
- 対象:
  - /metrics エンドポイントの追加
  - HTTP リクエストメトリクス（カウンター、ヒストグラム）
  - ストレージメトリクス（バケット数、オブジェクト数、使用量）
  - エラーメトリクス（エラーコード別カウント）
  - アップタイム、Go ランタイムメトリクス

- 対象外:
  - カスタムアラートルール（Prometheus 側で設定）
  - Grafana ダッシュボード（別途提供）

## 主な仕様
- Prometheus クライアントライブラリを使用
- メトリクス例:
  - `s3_requests_total{method, status}`: リクエスト総数
  - `s3_request_duration_seconds{method}`: リクエスト時間
  - `s3_bucket_count`: バケット数
  - `s3_object_count{bucket}`: オブジェクト数
  - `s3_storage_bytes{bucket}`: ストレージ使用量

## ステータス
Status: BACKLOG
