# guardrake

バックグラウンドで動くコーディングエージェントを、人が見守り、承認するための管理画面(画面上の名称は「AGENT SANDBOX」)。

現在は[開発の段階](docs/spec/04-roadmap.md)の 1(サンドボックス)まで実装しています。

## サンドボックスを試す

Go 1.27 以上と git が必要です。ゲストに 4 GiB 弱のメモリを割り当てます。

```sh
cp -r backend/testdata/sample /tmp/sample
cd backend
go run . -workspace /tmp/sample -timeout 15m
```

標準出力に差分、標準エラーにコマンドの出力を書きます。実行するコマンドは引数で変えられます(既定は `go test ./...`)。

```sh
cd backend
go test ./...                            # 仮想マシンを使わないテスト
GUARDRAKE_SANDBOX_TEST=1 go test ./...  # 仮想マシンを起動するテストも実行
```

## ドキュメント

| ファイル | 内容 |
| --- | --- |
| [docs/spec/00-overview.md](docs/spec/00-overview.md) | 概要、用語、状態、承認フロー、安全要件 |
| [docs/spec/01-common.md](docs/spec/01-common.md) | 共通レイアウト、画面一覧、デザインシステム |
| [docs/spec/screens/](docs/spec/screens/) | 画面ごとの仕様 |

## デザインの参照元

- デザインシステム: [Agent Sandbox](https://claude.ai/artifact/GQQ4iLx9KwsVokWJqTWCYb)(版 `1797085337-b04b`)
- 画面デザイン: [Agent Sandbox 管理画面](https://claude.ai/artifact/3mPsS5LhuCZjRHmEC1mjfq)(版 `1797088540-bbdf`)

仕様書は上記の版をもとに、2026-12-13 に作成しました。どちらもオーナーのみ閲覧できます。
