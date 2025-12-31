# ListObjects v1 API の実装

## 背景/目的
ListObjects v1 API は、古い AWS SDK や一部のクライアントツールで使用されている API です。
現在は ListObjectsV2 が推奨されていますが、レガシーシステムとの互換性のために v1 も必要です。

## スコープ
- 対象:
  - ListObjects v1 API の実装（GET /{bucket} without list-type）
  - marker と delimiter パラメータの対応
  - 共通プレフィックスのサポート

- 対象外:
  - ListObjectsV2 の置き換え（両方サポート）

## 主な違い
- v1: `marker` を使用、v2: `continuation-token` を使用
- v1: `CommonPrefixes` サポート、v2: より柔軟なフィルタリング
- v1: レスポンス形式が若干異なる

## ステータス
Status: BACKLOG
