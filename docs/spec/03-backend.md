# バックエンド仕様

個人の開発環境向けの、サーバーレスのバックグラウンドコーディングエージェント。Web UI、Slack、GitHub から依頼を受け、隔離サンドボックスでコードを修正してテストし、人の承認後に PR を作る。

隔離方式、LLM、認証、リソース上限は[技術方針](02-architecture.md)に従う。

## コストの目標

- インフラ費用は月 1〜2 USD(LLM のトークン料金を除く)。
- Kubernetes / EKS は使わない(固定費が高いため)。
- NAT Gateway を使わない。VPC に置かないか、受信を遮断したパブリックサブネットに置く。
- シークレットは SSM Parameter Store の `SecureString` に置く(Secrets Manager は使わない)。
- CloudWatch Logs の保持は 7 日。ECR はライフサイクルポリシーで直近 2 イメージだけ残す。

概算: 関数メモリ 10 GB の場合、Lambda の無料枠(月 40 万 GB 秒)は 10 分の実行で月 66 回分にあたる。これを超えると目標を超える可能性がある。

## 構成

```mermaid
flowchart TD
    web[Web UI / Next.js] --> ingest[受付 Lambda + API Gateway]
    slack[Slack] --> ingest
    gh[GitHub Webhook] --> ingest
    ingest -->|署名検証と正規化| sqs[SQS]
    sqs --> worker[ワーカー Lambda / Go]
    worker --> sandbox[go-linux ゲスト]
    worker --> llm[Vertex AI Gemini Neon]
    worker --> claude[go-linux ゲストの Claude Code]
    web --> login[ログイン Lambda] --> ssm[(SSM: Claude のトークン)]
    worker --> db[(DynamoDB: 状態とログ)]
    worker --> s3[(S3: 成果物)]
    worker --> approve[承認: Web UI / Slack / GitHub]
    approve --> publish[PR 作成]
    publish --> pr[GitHub PR]
```

| 要素 | 内容 |
| --- | --- |
| 言語 | Go(バックエンド)、Next.js(Web UI) |
| ワーカー | Lambda(ARM64、`provided.al2023`)、タイムアウトは最長 30 分 |
| 代替の実行基盤 | 30 分を超えるタスクが常態化した場合に限り、ECS on Fargate(`RunTask`) |
| リージョン | `ap-northeast-1` |
| IaC | Terraform。State は foundation、data、app の 3 つ([infra/README.md](../../infra/README.md)) |
| ドメイン | `guardrake.o-ga09.com`(Cloudflare の DNS から API Gateway へ) |
| 画面への配信 | WebSocket または SSE(未決定) |

## 信頼の境界

| 区分 | 持つもの | 行うこと |
| --- | --- | --- |
| ホスト(信頼) | 認証情報 | 受付、Gemini の呼び出し、差分の抽出と検査、PR の作成 |
| Claude Code のゲスト(非信頼) | Claude のトークンだけ、IAM ロールなし | コードの編集とコマンドの実行 |
| テストのゲスト(非信頼) | 認証情報なし、IAM ロールなし | ビルドとテスト |

- ゲストはタスクごとに新しく起動し、終了後すぐに破棄する。
- テストのゲストは外部ネットワークに出られない。Claude Code のゲストは許可した接続先だけに出られる。どちらも `169.254.169.254` には到達できない。
- ゲストとのやり取りは、ホストがマウントしたワークスペースと、実行後の差分とログに限る。

go-linux はワーカーと同じプロセス内で動く。そのため[権限の分離](02-architecture.md#権限の分離)に従い、ワーカーには GitHub の認証情報を置かない。

この分離のため、GitHub の認証情報を持つ別の関数が、リポジトリのアーカイブを S3 に置き、ワーカーはそれを読む。PR の作成もこの関数が行う。依存モジュールはワーカーがホスト側で取得する。Slack への通知は未実装。

## 依頼の形式

受付 Lambda は、Slack のメンション、GitHub の Issue / PR コメント、Web UI の入力を次の形に揃えて SQS に送る。

```json
{
  "task_id": "task_142",
  "source_channel": "github|slack|web",
  "source_metadata": {
    "repo": "my-org/user-service",
    "branch": "main",
    "issue_number": 84,
    "slack_thread_ts": "1718293.001"
  },
  "user_prompt": "ページネーションの offset 計算を修正して、テストを書いてください。",
  "status": "pending"
}
```

## 状態

DynamoDB のシングルテーブルで `task_id`、状態、ログ、成果物の参照を管理する。パッチ、ベースコミット、テストログの本体は S3 に置く。

| 値 | 画面の表示 |
| --- | --- |
| `queued` | 待機中 |
| `running` | 稼働中 |
| `testing` | 稼働中(テスト中) |
| `awaiting_approval` | 承認待ち |
| `approved` | 承認済み |
| `completed` | 完了 |
| `failed` | 失敗 |

依頼の形式にある `pending` は、受付時点の値。画面の「破棄」は `discarded`。

## 実行の流れ

1. ワーカーが SQS からタスクを受け取り、対象ブランチのワークスペースを用意する。
2. Gemini が計画を立て、go-linux のゲストで動く Claude Code に指示する。
3. 別のゲストでテストを実行する(`go test` など)。
4. テストが失敗したら結果を Gemini に返し、Claude Code にやり直させる(最大 3 回)。
5. 成功したら差分を取り出して検査し、成果物を保存して `awaiting_approval` にする。Web UI と Slack / GitHub に通知する。
6. 人が「承認して PR を作成」を行う。
7. ホストが `agent/<内容>-<番号>` のブランチに承認済みのパッチを適用して push し、PR を開く。

## 差分の検査

次を含む差分は拒否する。

- `.github/workflows/` の変更
- シークレットを含むファイルの変更

## 未定義

- Slack と GitHub から承認する場合の、承認者の確認方法
- 再試行 3 回を含めて実行時間の上限を超えた場合の扱い
- Go 以外(`npm test` など)の依存の取得方法。決定済みなのは Go モジュールだけ

## Web UI の配置と認証

画面は静的ファイルとして S3 と CloudFront で配信し、Cognito でサインインする。API は API Gateway の JWT オーソライザーで守り、DynamoDB と S3 はサーバー側だけが読む。ロールは Cognito のグループ(`admin`、`approver`、`viewer`)で表す。
