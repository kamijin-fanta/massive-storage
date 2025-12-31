# Health Check Endpoint の実装

## 背景/目的
Kubernetes や Docker Compose などのオーケストレーションツールでの運用に必要な
ヘルスチェックエンドポイントを提供します。Liveness と Readiness の両方をサポートします。

## スコープ
- 対象:
  - /health エンドポイント（Liveness）
  - /ready エンドポイント（Readiness）
  - ストレージバックエンドの接続確認
  - 依存サービスの確認（将来の拡張）
  - ヘルスチェック結果の JSON 形式レスポンス

- 対象外:
  - 詳細なメトリクス（Prometheus で提供）

## 主な仕様
- GET /health: サーバーが起動しているかを確認（200 OK）
- GET /ready: サービスがリクエストを受け付けられるかを確認
  - ストレージバックエンドの接続確認
  - 設定ファイルの読み込み確認
- レスポンス形式: JSON
  ```json
  {
    "status": "healthy",
    "checks": {
      "storage": "ok",
      "config": "ok"
    }
  }
  ```

## ステータス
Status: BACKLOG
