# Bucket ACL の実装

## 背景/目的
Bucket ACL（Access Control List）は、バケットレベルでのアクセス制御を提供します。
複数のユーザーやグループに対して、異なる権限（READ, WRITE, FULL_CONTROL など）を付与できます。

## スコープ
- 対象:
  - PutBucketAcl API
  - GetBucketAcl API
  - 定義済み ACL（private, public-read, public-read-write など）
  - カスタム ACL の設定

- 対象外:
  - Bucket Policy（別の機能として実装）
  - IAM ポリシー（AWS の機能）

## 主な仕様
- Grantee: ユーザー ID、メールアドレス、または定義済みグループ
- Permission: READ, WRITE, READ_ACP, WRITE_ACP, FULL_CONTROL
- Canned ACL: private, public-read, public-read-write, authenticated-read

## ステータス
Status: BACKLOG
