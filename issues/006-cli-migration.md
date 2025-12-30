# Issue 006: github.com/urfave/cli を使用したCLI実装への移行

**Status: DONE**

## 概要

現在の実装は環境変数とJSONファイルのみで設定を管理しており、コマンドライン引数は一切サポートしていません。
本タスクでは、`github.com/urfave/cli/v2`を導入し、より柔軟で使いやすいCLIインターフェースを実装します。

## 現状分析

### 現在の設定管理方式

1. **設定ソース**:
   - JSONファイル（`CONFIG_FILE`環境変数で指定、デフォルト: `config.json`）
   - 環境変数（JSONファイルの値を上書き）
   - ハードコードされたデフォルト値

2. **設定項目**:
   - `DATA_DIR`: ストレージディレクトリ（デフォルト: `./data`）
   - `LISTEN_ADDR`: HTTPリッスンアドレス（デフォルト: `:8080`）
   - `ACCESS_KEY`: AWS署名用アクセスキー
   - `SECRET_KEY`: AWS署名用シークレットキー
   - `ENABLE_AUTH`: 認証の有効/無効（自動判定）
   - `MAX_OBJECT_SIZE`: 最大オブジェクトサイズ（デフォルト: 5GB）

3. **問題点**:
   - コマンドラインから設定を指定できない
   - ヘルプメッセージがない
   - バージョン情報の表示機能がない
   - サブコマンド（将来的な拡張）に対応していない

### ファイル構成

- `cmd/massive-storage/main.go`: エントリーポイント（シンプル）
- `pkg/config/config.go`: 設定管理ロジック

## 移行計画

### Phase 1: 依存関係の追加

```bash
go get github.com/urfave/cli/v2@latest
```

### Phase 2: CLI構造の設計

#### 2.1 コマンド構造

```
massive-storage [global options] command [command options] [arguments...]

COMMANDS:
   server     Start S3-compatible API server (default)
   version    Show version information
   help, h    Shows a list of commands or help for one command

GLOBAL OPTIONS:
   --help, -h     show help
   --version, -v  print the version
```

#### 2.2 サーバーコマンドのフラグ

```
USAGE:
   massive-storage server [command options]

OPTIONS:
   --config value, -c value          Load configuration from JSON file (default: "config.json") [$CONFIG_FILE]
   --data-dir value, -d value        Storage data directory (default: "./data") [$DATA_DIR]
   --listen value, -l value          HTTP server listen address (default: ":8080") [$LISTEN_ADDR]
   --access-key value                AWS access key for authentication [$ACCESS_KEY]
   --secret-key value                AWS secret key for authentication [$SECRET_KEY]
   --enable-auth                     Enable authentication (auto-detected if keys are set) [$ENABLE_AUTH]
   --max-object-size value           Maximum object size in bytes (default: 5368709120) [$MAX_OBJECT_SIZE]
   --help, -h                        show help
```

#### 2.3 優先順位（高い順）

1. コマンドラインフラグ
2. 環境変数
3. 設定ファイル（JSON）
4. デフォルト値

#### 2.4 設定ファイルの挙動

`--config`オプション（または`CONFIG_FILE`環境変数）の動作：

- **明示的に指定した場合**: ファイルが存在しない場合はエラーを返す
  ```bash
  # エラーになる
  ./massive-storage --config /path/to/nonexistent.json
  CONFIG_FILE=/path/to/nonexistent.json ./massive-storage
  ```

- **指定しなかった場合（デフォルト値）**: ファイルが存在しなくてもエラーにならず、他の設定ソースから読み込む
  ```bash
  # config.jsonが存在しなくてもOK（環境変数やCLIフラグで設定可能）
  ./massive-storage
  ```

### Phase 3: 実装ファイルの変更

#### 3.1 `cmd/massive-storage/main.go`の書き換え

**変更内容**:
- `urfave/cli`を使用したアプリケーション構造に変更
- `server`サブコマンドの実装（デフォルトアクション）
- グローバルフラグとコマンドフラグの定義
- バージョン情報の追加

**新しい構造**:
```go
package main

import (
    "fmt"
    "log"
    "os"

    "github.com/urfave/cli/v2"
    "github.com/kamijin-fanta/massive-storage/pkg/config"
    "github.com/kamijin-fanta/massive-storage/pkg/storage"
    "github.com/kamijin-fanta/massive-storage/pkg/s3"
)

var (
    Version   = "dev"
    GitCommit = "unknown"
    BuildDate = "unknown"
)

func main() {
    app := &cli.App{
        Name:    "massive-storage",
        Usage:   "S3-compatible object storage server",
        Version: fmt.Sprintf("%s (commit: %s, built: %s)", Version, GitCommit, BuildDate),
        Commands: []*cli.Command{
            serverCommand(),
        },
        Action: func(c *cli.Context) error {
            // デフォルトでserverコマンドを実行
            return serverCommand().Action(c)
        },
    }

    if err := app.Run(os.Args); err != nil {
        log.Fatal(err)
    }
}

func serverCommand() *cli.Command {
    return &cli.Command{
        Name:    "server",
        Aliases: []string{"s", "serve"},
        Usage:   "Start S3-compatible API server",
        Flags: []cli.Flag{
            &cli.StringFlag{
                Name:    "config",
                Aliases: []string{"c"},
                Usage:   "Load configuration from JSON `FILE`",
                EnvVars: []string{"CONFIG_FILE"},
                Value:   "config.json",
            },
            &cli.StringFlag{
                Name:    "data-dir",
                Aliases: []string{"d"},
                Usage:   "Storage data `DIRECTORY`",
                EnvVars: []string{"DATA_DIR"},
                Value:   "./data",
            },
            &cli.StringFlag{
                Name:    "listen",
                Aliases: []string{"l"},
                Usage:   "HTTP server listen `ADDRESS`",
                EnvVars: []string{"LISTEN_ADDR"},
                Value:   ":8080",
            },
            &cli.StringFlag{
                Name:    "access-key",
                Usage:   "AWS access key for authentication",
                EnvVars: []string{"ACCESS_KEY"},
            },
            &cli.StringFlag{
                Name:    "secret-key",
                Usage:   "AWS secret key for authentication",
                EnvVars: []string{"SECRET_KEY"},
            },
            &cli.BoolFlag{
                Name:    "enable-auth",
                Usage:   "Enable authentication (auto-detected if keys are set)",
                EnvVars: []string{"ENABLE_AUTH"},
            },
            &cli.Int64Flag{
                Name:    "max-object-size",
                Usage:   "Maximum object size in bytes",
                EnvVars: []string{"MAX_OBJECT_SIZE"},
                Value:   5368709120, // 5GB
            },
        },
        Action: runServer,
    }
}

func runServer(c *cli.Context) error {
    // 設定をロード（優先順位: CLI > 環境変数 > JSON > デフォルト）
    cfg, err := config.LoadConfigWithCLI(c)
    if err != nil {
        return fmt.Errorf("failed to load config: %w", err)
    }

    // 以降は既存のロジック
    store, err := storage.NewLocalFS(cfg.DataDir)
    if err != nil {
        return fmt.Errorf("failed to initialize storage: %w", err)
    }

    handler := s3.NewHandlerWithConfig(store, cfg.AccessKey, cfg.SecretKey, cfg.EnableAuth, cfg.MaxObjectSize)

    log.Printf("Starting massive-storage server on %s", cfg.ListenAddr)
    log.Printf("Data directory: %s", cfg.DataDir)
    log.Printf("Authentication: %v", cfg.EnableAuth)

    return http.ListenAndServe(cfg.ListenAddr, handler)
}
```

#### 3.2 `pkg/config/config.go`の拡張

**追加内容**:
- `LoadConfigWithCLI(c *cli.Context) (*Config, error)`: CLI引数を優先する新しいローダー
- 既存の`LoadConfig()`は後方互換性のため残す

**新しい関数**:
```go
// LoadConfigWithCLI loads configuration with CLI context priority:
// 1. CLI flags (highest priority)
// 2. Environment variables
// 3. JSON config file
// 4. Default values (lowest priority)
func LoadConfigWithCLI(c *cli.Context) (*Config, error) {
    // まず既存のLoadConfigを呼び出し（JSON + 環境変数 + デフォルト）
    cfg, err := loadConfigFromFile(c.String("config"))
    if err != nil && !os.IsNotExist(err) {
        return nil, fmt.Errorf("failed to load config file: %w", err)
    }
    if cfg == nil {
        cfg = &Config{}
    }

    // 環境変数で上書き（既存ロジック）
    applyEnvironmentVariables(cfg)

    // CLIフラグで上書き（最優先）
    applyCLIFlags(cfg, c)

    // バリデーション
    if err := validateConfig(cfg); err != nil {
        return nil, err
    }

    return cfg, nil
}

func applyCLIFlags(cfg *Config, c *cli.Context) {
    if c.IsSet("data-dir") {
        cfg.DataDir = c.String("data-dir")
    }
    if c.IsSet("listen") {
        cfg.ListenAddr = c.String("listen")
    }
    if c.IsSet("access-key") {
        cfg.AccessKey = c.String("access-key")
    }
    if c.IsSet("secret-key") {
        cfg.SecretKey = c.String("secret-key")
    }
    if c.IsSet("enable-auth") {
        cfg.EnableAuth = c.Bool("enable-auth")
    } else if cfg.AccessKey != "" && cfg.SecretKey != "" {
        // 自動判定ロジック
        cfg.EnableAuth = true
    }
    if c.IsSet("max-object-size") {
        cfg.MaxObjectSize = c.Int64("max-object-size")
    }
}

func validateConfig(cfg *Config) error {
    if cfg.EnableAuth && (cfg.AccessKey == "" || cfg.SecretKey == "") {
        return fmt.Errorf("authentication is enabled but ACCESS_KEY or SECRET_KEY is not set")
    }
    if cfg.MaxObjectSize <= 0 {
        return fmt.Errorf("max-object-size must be positive")
    }
    return nil
}
```

### Phase 4: テストの追加

#### 4.1 `pkg/config/config_cli_test.go`

```go
package config

import (
    "flag"
    "os"
    "testing"

    "github.com/urfave/cli/v2"
)

func TestLoadConfigWithCLI_FlagsPriority(t *testing.T) {
    // CLIフラグが環境変数より優先されることをテスト
}

func TestLoadConfigWithCLI_DefaultValues(t *testing.T) {
    // デフォルト値が正しく設定されることをテスト
}

func TestLoadConfigWithCLI_Validation(t *testing.T) {
    // バリデーションが機能することをテスト
}
```

### Phase 5: ビルド・リリース設定の更新

#### 5.1 Makefileの追加（オプション）

```makefile
VERSION ?= $(shell git describe --tags --always --dirty)
COMMIT := $(shell git rev-parse --short HEAD)
BUILD_DATE := $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")

LDFLAGS := -X main.Version=$(VERSION) \
           -X main.GitCommit=$(COMMIT) \
           -X main.BuildDate=$(BUILD_DATE)

.PHONY: build
build:
	go build -ldflags "$(LDFLAGS)" -o bin/massive-storage ./cmd/massive-storage

.PHONY: install
install:
	go install -ldflags "$(LDFLAGS)" ./cmd/massive-storage

.PHONY: test
test:
	go test -v ./...
```

### Phase 6: ドキュメントの更新

#### 6.1 README.mdの更新

- CLI使用例の追加
- フラグの説明
- 環境変数との併用方法
- 設定優先順位の説明

#### 6.2 使用例の追加

```bash
# デフォルト設定で起動
./massive-storage

# カスタムポートで起動
./massive-storage --listen :9000

# 認証を有効にして起動
./massive-storage --access-key AKIAIOSFODNN7EXAMPLE \
                  --secret-key wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY

# 設定ファイルとCLIフラグを組み合わせ
./massive-storage --config production.json --listen :443

# バージョン確認
./massive-storage --version

# ヘルプ表示
./massive-storage --help
./massive-storage server --help
```

## 実装タスクリスト

### 必須タスク

- [x] Phase 1: `github.com/urfave/cli/v2`依存関係の追加
- [x] Phase 2: `cmd/massive-storage/main.go`の書き換え
  - [x] cliアプリケーション構造の実装
  - [x] serverサブコマンドの実装
  - [x] フラグ定義
  - [x] バージョン情報の組み込み
- [x] Phase 3: `pkg/config/config.go`の拡張
  - [x] `LoadConfigWithCLI()`関数の追加
  - [x] `applyCLIFlags()`関数の実装
  - [x] `validateConfig()`関数の実装
  - [x] 既存の`LoadConfig()`の後方互換性確認
  - [x] `--config`オプション明示時のファイル不在エラー対応
- [x] Phase 4: テストの追加
  - [x] `config_cli_test.go`の作成
  - [x] CLI優先順位テスト
  - [x] バリデーションテスト
  - [x] 設定ファイル不在時の挙動テスト
- [x] Phase 5: 既存テストの動作確認
  - [x] `go test ./...`で全テストがパスすることを確認
- [x] Phase 6: ビルド確認
  - [x] `go build`が成功することを確認
  - [x] 実行ファイルの動作確認

### オプションタスク

- [ ] Makefileの追加
- [ ] GoReleaserの設定（リリース自動化）
- [ ] README.mdのCLI使用例セクション追加
- [ ] `--help`出力の日本語化（`cli.HelpFlag`のカスタマイズ）

## 後方互換性

### 環境変数サポートの維持

既存の環境変数ベースの設定方式は完全に維持されます。
既存のデプロイメント（Dockerコンテナ、systemdサービスなど）は変更なしで動作します。

### 移行パス

1. **既存環境**: そのまま動作（環境変数 + JSONファイル）
2. **新規環境**: CLIフラグを活用可能
3. **ハイブリッド**: 環境変数とCLIフラグの併用可能

## リスク分析

### Low Risk

- `urfave/cli`は成熟したライブラリ（広く使用されている）
- 既存の設定ロジックは維持（拡張のみ）
- 後方互換性が保たれる

### 要注意点

- `cli.Context.IsSet()`の動作確認（環境変数とフラグの区別）
- テストカバレッジの維持
- ドキュメントの整備

## 成功基準

1. ✅ `go test ./...`が全てパス
2. ✅ `--help`でわかりやすいヘルプが表示される
3. ✅ `--version`でバージョン情報が表示される
4. ✅ 既存の環境変数ベースの起動方法が動作する
5. ✅ CLIフラグが環境変数より優先される
6. ✅ 設定ファイル、環境変数、CLIフラグを混在して使用できる

## 参考資料

- [urfave/cli v2 Documentation](https://cli.urfave.org/v2/)
- [urfave/cli GitHub](https://github.com/urfave/cli)
- 類似プロジェクトのCLI実装例:
  - MinIO: `github.com/urfave/cli`使用
  - Docker CLI: `github.com/spf13/cobra`使用
  - Kubernetes: `github.com/spf13/cobra`使用

## タイムライン

- **設計・計画**: 完了
- **実装**: 2-3時間（フラグ定義、設定ロード、テスト）
- **テスト**: 1時間
- **ドキュメント**: 1時間

**合計見積もり**: 4-5時間
