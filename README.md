# guardrake

バックグラウンドで動くコーディングエージェントを、人が見守り、承認するための管理画面(画面上の名称は「AGENT SANDBOX」)。

現在は[開発の段階](docs/spec/04-roadmap.md)の 4 のうち、差分の検査、画面からの承認、Pull Request の作成までのコードを実装しています。AWS にはまだ適用していません。インフラの適用手順は[infra/README.md](infra/README.md)にあります。管理画面は段階の外で実装していて、起動方法は[web/README.md](web/README.md)にあります。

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
GUARDRAKE_CLAUDE_DIR=<ディレクトリ> go test ./...  # Claude Code を起動するテストも実行
```

## エージェントに依頼する

Vertex AI の Gemini を呼び出せる Google Cloud プロジェクトと、アプリケーションのデフォルト認証情報(`gcloud auth application-default login`)が必要です。コードの変更は、サンドボックス内の Claude Code が行います。`claude setup-token` で取得したトークンを `CLAUDE_CODE_OAUTH_TOKEN` に設定し、linux/arm64(musl)版の CLI を置いたディレクトリ(`bin/claude` と、`lib/` に `libgcc_s.so.1` と `libstdc++.so.6`)を `-claude` で指定します。ワークスペースのコードは Vertex AI と Claude に送られ、直接書き換わります。

```sh
cp -r backend/testdata/sample /tmp/sample
cd backend
go run . -workspace /tmp/sample -project <プロジェクト ID> -claude <ディレクトリ> -timeout 30m \
  -task "Offset が page 0 以下でも 0 を返すようにして、テストを足してください。"
```

- モデルは `-model`(既定 `gemini-4-neon`)、ロケーションは `-location`(既定 `global`)で変えられます。
- オーケストレータは、挨拶や質問、壁打ちには自分で答え、作業が要る依頼だけを Claude Code に渡します。ホストはテストを実行せず、成否も判定しません。
- テストなどのコマンドが必要なら、モデルが `run_command` で呼びます(最大 10 回)。
- 変更が出なかった依頼は、失敗ではなく回答だけで完了します(承認と Pull Request はありません)。
- `-task` を付けた場合、`-timeout` は依頼全体の上限です。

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
