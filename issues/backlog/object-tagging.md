# Object Tagging の実装

## 背景/目的
Object Tagging は、オブジェクトにキー・バリューペアのメタデータ（タグ）を付与する機能です。
タグを使用することで、オブジェクトの分類、ライフサイクルルールの適用、アクセス制御などが可能になります。

## スコープ
- 対象:
  - PutObjectTagging API
  - GetObjectTagging API
  - DeleteObjectTagging API
  - PutObject 時のタグ指定（x-amz-tagging ヘッダー）
  - タグを使用したフィルタリング

- 対象外:
  - タグベースのアクセス制御（将来の拡張）
  - タグベースのライフサイクルルール（将来の拡張）

## 主な仕様
- 最大 10 個のタグをオブジェクトに付与可能
- タグキー: 最大 128 文字
- タグ値: 最大 256 文字
- URL エンコードされた XML または クエリ文字列形式

## ステータス
Status: BACKLOG
