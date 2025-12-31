# Object ACL の実装

## 背景/目的
Object ACL は、個別のオブジェクトに対するアクセス制御を提供します。
バケット ACL とは独立して、オブジェクトごとに異なる権限を設定できます。

## スコープ
- 対象:
  - PutObjectAcl API
  - GetObjectAcl API
  - PutObject 時の ACL 指定（x-amz-acl ヘッダー）
  - 定義済み ACL（private, public-read など）
  - カスタム ACL の設定

- 対象外:
  - オブジェクト単位のポリシー（Bucket Policy で対応）

## 主な仕様
- Bucket ACL と同様の Permission と Grantee
- PutObject 時にデフォルト ACL を指定可能
- バケット ACL よりも優先される

## ステータス
Status: BACKLOG
