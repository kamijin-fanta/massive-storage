# CI/CD Pipeline の実装

## 背景/目的
GitHub Actions を使用した CI/CD パイプラインを構築し、
自動テスト、ビルド、リリースを実現します。

## スコープ
- 対象:
  - GitHub Actions ワークフローの作成
  - プルリクエストでの自動テスト実行
  - コードカバレッジレポート
  - リンター（golangci-lint）の実行
  - セキュリティスキャン（gosec）
  - タグプッシュ時の自動リリース
  - マルチプラットフォームビルド（Linux, macOS, Windows）
  - Docker イメージの自動ビルドとプッシュ

- 対象外:
  - 自動デプロイ（CD）は将来の拡張

## 主なワークフロー
1. **Test**: プルリクエストでテスト実行
2. **Lint**: golangci-lint でコード品質チェック
3. **Security**: gosec でセキュリティスキャン
4. **Release**: タグプッシュでバイナリとイメージをリリース

## ステータス
Status: IN_PROGRESS
