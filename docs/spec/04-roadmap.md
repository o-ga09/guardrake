# 開発の段階

段階 4 のうち、差分の検査と画面からの承認、PR の作成までのコードを実装した。AWS にはまだ適用していない。次は未確認。

- Lambda 上の起動
- 実際の Gemini の呼び出し(モデルを差し替えたテストだけで確かめた)
- 有効なトークンでの Claude のログインと実行(ゲストで CLI が起動し、認可 URL が出て、無効なトークンが拒否されることまで確かめた)
- Terraform の plan と apply(validate だけで確かめた)

段階 3 で次が残った。

- PR のコメントからの依頼(Webhook の内容にブランチ名がない)

Google Cloud への OIDC(Workload Identity Federation)の認証は段階 3 で定義した(`infra/foundation`)。手元で動かすときはアプリケーションのデフォルト認証情報を使う。

## ディレクトリ構成

```
backend/   # Go。直下にフラットに置き、pkg/ や internal/ は作らない
web/       # Next.js(画面。モックは開発サーバーだけ)
infra/     # Terraform(foundation、data、app)
docs/
```

## 段階

| 段階 | 内容 |
| --- | --- |
| 1. サンドボックス | go-linux の初期化、ワークスペースのマウント、テストコマンドの実行、標準出力と標準エラーの取得、`git diff` の抽出 |
| 2. オーケストレータと LLM | プロンプト、編集とテストのツール呼び出し、再試行のループ |
| 3. インフラと受付 | SQS、DynamoDB、S3、API Gateway、Lambda を IaC で定義(NAT Gateway なし) |
| 4. 安全装置と承認 | 差分の検査、承認の Webhook ハンドラ |

段階 1 の最初に、[go-linux の検証項目](02-architecture.md#隔離方式-go-linux)を確かめる。
