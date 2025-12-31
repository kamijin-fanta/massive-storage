# Coding Agent Notes

- このリポジトリの計画/設計/課題ドキュメントは日本語で Markdown 作成する。
- 開発計画は必ず `./issues/` 以下に `NNN-<slug>.md` 形式で保存する。
- 追加・更新する計画ドキュメントは `./issues/000-template.md` の章立てに合わせる。
- テストは `go test` でローカルの S3 互換エンドポイントを立ち上げ、MinIO Go Client SDK と AWS SDK for Go v2 の両方で検証する。

## 作業開始前のルール

**問題解決や新機能実装を行う前に、必ず以下を実施する：**

1. `./issues/` 以下に新しい issue ファイルを作成する（例: `007-feature-name.md`）
2. issue ファイルにはテンプレートを元に記載する： `./issues/000-template.md`
   - 注意: コードは、シグネチャ,struct,interface,コアロジックとなる簡潔なコードスニペットのみに留める
3. ユーザーに計画を提示し、承認を得てから実装を開始する
4. 小規模な修正（typo、リファクタリング）の場合は、既存 issue に追記するか判断する

**例外：** ユーザーが明示的に「計画不要」と指示した場合のみスキップ可能

## ビルド規約

- **ビルド出力先**: `go build` は必ずプロジェクトルート直下の `./massive-storage` に出力する
  ```bash
  go build -o ./massive-storage ./cmd/massive-storage
  ```
- `./bin/`、`./build/`、その他のディレクトリへのビルドは**禁止**
- `.gitignore` により `/massive-storage` はバージョン管理対象外に設定済み
- ビルド確認時は必ず `./massive-storage --help` で実行可能かテストする

## Issue 完了時のワークフロー

各 issue の実装が完了したら、以下の手順を実行する：

1. 該当 issue ファイルの受け入れ条件をすべて `[x]` でチェックする
2. ステータスを `Status: DONE` に更新する
3. `.gitignore` が適切に設定されていることを確認する
4. `go build ./...` と `go test ./...` が成功することを確認する
5. git commit を実行し、issue の内容を要約したコミットメッセージを作成する
6. 次の issue に進む前に、現在の実装状態を確認する
