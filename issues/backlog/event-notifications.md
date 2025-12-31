# Event Notifications の実装

## 背景/目的
Event Notifications は、バケット内のイベント（オブジェクトの作成、削除など）を
外部システムに通知する機能です。Webhook、Queue、SNS などへの通知が可能です。

## スコープ
- 対象:
  - PutBucketNotificationConfiguration API
  - GetBucketNotificationConfiguration API
  - イベントタイプ: s3:ObjectCreated:*, s3:ObjectRemoved:* など
  - 通知先: HTTP Webhook（カスタムエンドポイント）
  - フィルタリング: Prefix, Suffix によるフィルタ

- 対象外:
  - AWS SNS/SQS との連携（AWS 固有の機能）
  - Lambda 関数のトリガー（AWS 固有の機能）

## 主な仕様
- イベント: PUT, POST, COPY, DELETE など
- フィルター: プレフィックス、サフィックス
- 通知形式: JSON
- 非同期配信（バックグラウンドワーカー）

## ステータス
Status: BACKLOG
