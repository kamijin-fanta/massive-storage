# Virtual Host Style アクセスの実装

## 背景/目的
Virtual Host Style は、バケット名をホスト名の一部として使用するアクセス方式です。
現在はパス形式（http://localhost:8080/bucket/object）のみサポートしていますが、
仮想ホスト形式（http://bucket.localhost:8080/object）もサポートします。

## スコープ
- 対象:
  - 仮想ホスト形式のリクエスト処理
  - Host ヘッダーからバケット名を抽出
  - DNS ワイルドカード対応（*.s3.example.com）
  - パス形式との両方をサポート

- 対象外:
  - 実際の DNS 設定（ユーザー側で設定）
  - SSL/TLS 証明書の管理

## 主な仕様
- 形式: http://{bucket}.{endpoint}/{key}
- Host ヘッダーからバケット名を抽出
- 設定で有効/無効を切り替え可能

## ステータス
Status: BACKLOG
