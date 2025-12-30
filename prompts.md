# 2025-12-30 Development Plan for S3-Compatible Object Storage in Go

このリポジトリで go で S3 互換のオブジェクトストレージを開発する。そのために必要な開発計画をいくつかのステップに分割して `./issues/` 以下に `001-first-impls.md` のような形で生成するのがこの作業の目的だ。

文書化のルールは以下の通り

- 基本的に日本語で markdown 文書は作成する。
- このルールや issues 以下に計画を格納するというルールを、Coding Agent がチェックする場所に明記する

開発の概要は以下の通り　以下は順不同で記述しており、実際は実装効率の良い形で計画を立てること

- まずは minio,rustfs のように、例えばローカルの `./data/` ディレクトリ以下をオブジェクトストレージとして公開するような形を目指す
- 基本的な API を実装する: HeadBucket, ListBuckets, CreateBucket, DeleteBucket, HeadObject, PutObject, GetObject, ListObjectsV2, DeleteObject
- 一旦は Path Style Access のみ対応とする
- go test で、ローカルの S3 互換エンドポイントを立ち上げ、MinIO Go Client SDK と AWS SDK for Go v2 の両方ですべてのエンドポイントをテストする。これ以降の開発に関しても全てテストを追記してパスすることを確認する。
- 一通りの実装が完了すれば、AWS Signature Version 4 の署名検証を実装する
- ファイルのメタデータの保存が必要であれば、minio,rustfs のようにサイドカーもしくは埋め込んだ形で保存を行う。
- 実装の当初は Md5 のみのチェックサムをサポートする。すべて管理ょすれば CRC64NVME 等を用いたオブジェクト整合性をサポートする。

`./issues` 以下のファイルは、人間がレビューし、その後に Codex Agent, Claude Code が読み取って処理を行う。必要に応じて、完了マーカーや章立てを記述したファイルフォーマットのテンプレートのファイルも生成する。

# 補足: Skills の定義について

今回必要な Skills はありますか？必要であれば、Codex Agent, Claude Code の両方で呼び出せる形で定義したいです。現時点においては定義が不要であれば定義する必要はありません。将来的に必要になるタイミングが予見される場合は、issues の該当ステップに計画を追加すること。
