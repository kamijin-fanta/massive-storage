# Dockerfile と Docker Compose の作成

## 背景/目的
Docker を使用した簡単なデプロイを実現します。
開発環境と本番環境の両方で使用できるコンテナイメージを提供します。

## スコープ
- 対象:
  - Dockerfile の作成（マルチステージビルド）
  - docker-compose.yml の作成
  - .dockerignore の作成
  - ボリュームマウントの設定
  - 環境変数による設定
  - ヘルスチェックの設定
  - マルチアーキテクチャビルド（amd64, arm64）

- 対象外:
  - Kubernetes マニフェスト（別 issue）

## 主な内容

### Dockerfile
- マルチステージビルド（ビルドステージ + ランタイムステージ）
- 軽量なベースイメージ（alpine または distroless）
- 非 root ユーザーでの実行
- ヘルスチェック設定

### docker-compose.yml
- サービス定義
- ボリュームマウント（データディレクトリ）
- 環境変数の設定例
- ポート公開
- 開発環境用の設定

## ステータス
Status: COMPLETED

## 完了内容
- ✅ Dockerfile の作成（マルチステージビルド、非rootユーザー、ヘルスチェック）
- ✅ docker-compose.yml の作成（local/distributed プロファイル対応）
- ✅ .dockerignore の作成
- ✅ ボリュームマウント、環境変数、ヘルスチェックの設定
- ✅ マルチアーキテクチャビルド対応（ドキュメント化）
