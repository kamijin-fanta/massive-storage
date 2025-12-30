# Coding Agent Notes

- このリポジトリの計画/設計/課題ドキュメントは日本語でMarkdown作成する。
- 開発計画は必ず `./issues/` 以下に `NNN-<slug>.md` 形式で保存する。
- 追加・更新する計画ドキュメントは `./issues/000-template.md` の章立てに合わせる。
- テストは `go test` でローカルのS3互換エンドポイントを立ち上げ、MinIO Go Client SDKとAWS SDK for Go v2の両方で検証する。
