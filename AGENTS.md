# Coding Agent Notes

- このリポジトリの計画/設計/課題ドキュメントは日本語でMarkdown作成する。
- 開発計画は必ず `./issues/` 以下に `NNN-<slug>.md` 形式で保存する。
- 追加・更新する計画ドキュメントは `./issues/000-template.md` の章立てに合わせる。
- テストは `go test` でローカルのS3互換エンドポイントを立ち上げ、MinIO Go Client SDKとAWS SDK for Go v2の両方で検証する。

## Issue完了時のワークフロー

各issueの実装が完了したら、以下の手順を実行する：

1. 該当issueファイルの受け入れ条件をすべて `[x]` でチェックする
2. ステータスを `Status: DONE` に更新する
3. `.gitignore` が適切に設定されていることを確認する
4. `go build ./...` と `go test ./...` が成功することを確認する
5. git commitを実行し、issueの内容を要約したコミットメッセージを作成する
6. 次のissueに進む前に、現在の実装状態を確認する
