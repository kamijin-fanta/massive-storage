# Website Hosting の実装

## 背景/目的
Website Hosting は、S3 バケットを静的ウェブサイトとしてホスティングする機能です。
インデックスドキュメント（index.html）やエラードキュメント（404.html）を設定し、
Web サーバーとして動作させることができます。

## スコープ
- 対象:
  - PutBucketWebsite API
  - GetBucketWebsite API
  - DeleteBucketWebsite API
  - インデックスドキュメントの自動配信
  - エラードキュメントの自動配信
  - ディレクトリインデックス（trailing slash の処理）

- 対象外:
  - リダイレクトルール（高度な機能として将来実装）
  - カスタムドメインの CNAME 設定（DNS 設定）

## 主な仕様
- IndexDocument: デフォルトのドキュメント（例: index.html）
- ErrorDocument: エラー時のドキュメント（例: 404.html）
- Content-Type の自動推定
- ディレクトリアクセス時のインデックス配信

## ステータス
Status: BACKLOG
