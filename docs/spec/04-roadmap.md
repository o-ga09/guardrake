# 開発の段階

実装は未着手。

## ディレクトリ構成(例)

```
cmd/worker/
pkg/sandbox/
pkg/llm/
pkg/git/
pkg/notification/
```

## 段階

| 段階 | 内容 |
| --- | --- |
| 1. サンドボックス(`pkg/sandbox`) | go-linux の初期化、ワークスペースのマウント、テストコマンドの実行、標準出力と標準エラーの取得、`git diff` の抽出 |
| 2. オーケストレータと LLM(`pkg/llm`、`cmd/worker`) | プロンプト、編集とテストのツール呼び出し、再試行のループ |
| 3. インフラと受付 | SQS、DynamoDB、S3、API Gateway、Lambda を IaC で定義(NAT Gateway なし) |
| 4. 安全装置と承認 | 差分の検査、承認の Webhook ハンドラ |

段階 1 の最初に、[go-linux の検証項目](02-architecture.md#隔離方式-go-linux)を確かめる。
