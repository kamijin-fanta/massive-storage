# S3互換HTTP API（基本API、Path Styleのみ）

## 背景/目的
ローカルFSのストレージ層をS3互換APIで公開し、基本操作を実行できるようにする。

## スコープ
- 対象: HeadBucket, ListBuckets, CreateBucket, DeleteBucket, HeadObject, PutObject, GetObject, ListObjectsV2, DeleteObject の実装
- 対象外: AWS Signature Version 4の署名検証、仮想ホスト形式（Virtual Host Style）

## 変更内容
- Path Style Accessのみ対応する（例: `/{bucket}/{object}`）。
- バケット操作とオブジェクト操作をHTTPハンドラとして実装する。
- XMLレスポンス（ListBuckets, ListObjectsV2など）とエラーレスポンスをS3互換に揃える。
- `Content-Type` と `ETag` をレスポンスヘッダに反映する。

## 受け入れ条件
- [x] 対象の9 APIがローカルFSストレージ層を通じて動作する。
- [x] Path Style以外のアクセスは未対応であることが明確に扱われる。
- [x] 代表的なエラー（NoSuchBucket, NoSuchKey, BucketNotEmpty 等）がS3互換のXMLで返る。

## テスト
- [x] API単体のハンドラテストを追加する（必要に応じて）。
- [ ] 統合テストは `issues/003` のシナリオで実施する。

## 補足
この段階では認証なしで動かす（署名検証は後続タスクで実装）。

## ステータス
Status: DONE
