# Structured Logging の実装

## 背景/目的
現在は標準の log パッケージを使用していますが、プロダクション運用では
構造化ログ（JSON 形式）とログレベル制御が必要です。
ログ集約ツール（Elasticsearch, Loki など）との連携を容易にします。

## スコープ
- 対象:
  - 構造化ログライブラリの導入（zerolog, zap, または slog）
  - ログレベル制御（DEBUG, INFO, WARN, ERROR）
  - JSON 形式のログ出力
  - リクエストごとのトレース ID
  - ログローテーション設定
  - 設定ファイルでのログレベル変更

- 対象外:
  - ログ集約システムの構築（外部ツール）

## 主な仕様
- ログフィールド: timestamp, level, message, trace_id, method, path, status, duration など
- 出力形式: JSON（本番）、テキスト（開発）
- ログレベル: 環境変数または設定ファイルで指定
- アクセスログとエラーログの分離

## ステータス
Status: BACKLOG
