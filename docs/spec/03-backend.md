# バックエンド仕様

個人の開発環境向けの、サーバーレスのバックグラウンドコーディングエージェント。Web UI、Slack、GitHub から依頼を受け、隔離サンドボックスでコードを修正してテストし、人の承認後に PR を作る。

隔離方式、LLM、認証、リソース上限は[技術方針](02-architecture.md)に従う。

## コストの目標

- インフラ費用は月 1〜2 USD(LLM のトークン料金を除く)。
- Kubernetes / EKS は使わない(固定費が高いため)。
- NAT Gateway を使わない。VPC に置かないか、受信を遮断したパブリックサブネットに置く。
- シークレットは SSM Parameter Store の `SecureString` に置く(Secrets Manager は使わない)。
- CloudWatch Logs の保持は 7 日。ECR はライフサイクルポリシーで直近 2 イメージだけ残す。

概算: 関数メモリ 10 GB の場合(現在は 3008 MB)、Lambda の無料枠(月 40 万 GB 秒)は 10 分の実行で月 66 回分にあたる。これを超えると目標を超える可能性がある。

## 構成

```mermaid
flowchart TD
    web[Web UI / Next.js] --> api[API Lambda + API Gateway]
    slack[Slack] --> ingest[受付 Lambda + API Gateway]
    gh[GitHub Webhook] --> ingest
    api -->|StartExecution / SendTaskSuccess| sfn[Step Functions Standard]
    ingest -->|署名検証 / StartExecution / SendTaskSuccess| sfn
    ingest -->|CI ログ・レビュー取得 / 読み取り専用トークン| gh
    ingest -->|CI ログ保存| s3
    sfn -->|Prepare / Publish 同期 invoke| repo[リポジトリ Lambda / Go]
    sfn -->|RunAgent waitForTaskToken| sqs[SQS: tasks]
    sqs --> worker[ワーカー Lambda / Go]
    worker -->|SendTaskSuccess| sfn
    worker --> sandbox[go-linux ゲスト]
    worker --> llm[Vertex AI Gemini Neon]
    worker --> claude[go-linux ゲストの Claude Code]
    claude -->|Permit / Connect| gw[Egress Gateway / プロセス内]
    gw -->|credential 差し替え / 使用量計測| anthropic[Anthropic API]
    gw -->|許可済みドメイン:443 のみ| ext[外部ホスト]
    web --> login[ログイン Lambda] --> ssm[(SSM: Claude のトークン)]
    gw -.->|トークン読取| ssm
    sfn -->|状態更新 / 待機トークン保存| db[(DynamoDB: 状態とログ)]
    worker --> db
    worker --> s3[(S3: 成果物)]
    repo --> s3
    repo --> pr[GitHub PR]
```

| 要素 | 内容 |
| --- | --- |
| 言語 | Go(バックエンド)、Next.js(Web UI) |
| オーケストレーション | Step Functions (Standard)。1 タスク = 1 実行。状態遷移の正を保持し、承認待ちと CI 待ちは `waitForTaskToken` で待機する |
| ワーカー | Lambda(ARM64、`provided.al2023`)、タイムアウトは最長 30 分 |
| 代替の実行基盤 | 30 分を超えるタスクが常態化した場合に限り、ECS on Fargate(`RunTask`) |
| リージョン | `ap-northeast-1` |
| IaC | Terraform。State は foundation、data、app の 3 つ([infra/README.md](../../infra/README.md)) |
| ドメイン | `guardrake.o-ga09.com`(Cloudflare の DNS から API Gateway へ) |
| 画面への配信 | WebSocket または SSE(未決定) |

## 信頼の境界

| 区分 | 持つもの | 行うこと |
| --- | --- | --- |
| ホスト(信頼) | 認証情報(Egress Gateway が保持・差し替え) | 受付、Gemini の呼び出し、外向き通信の制御と使用量計測、差分の抽出と検査、PR の作成 |
| Claude Code のゲスト(非信頼) | credential なし(ダミー値のみ)、IAM ロールなし | コードの編集とコマンドの実行 |
| テストのゲスト(非信頼) | 認証情報なし、IAM ロールなし | ビルドとテスト |

- ゲストはタスクごとに新しく起動し、終了後すぐに破棄する。
- テストのゲストは外部ネットワークに出られない。Claude Code のゲストはホスト側プロセス内の Egress Gateway を通じて、許可した接続先だけに出られる。どちらも `169.254.169.254` やプライベート IP には到達できない。
- ゲストとのやり取りは、ホストがマウントしたワークスペースと、実行後の差分とログに限る。
- トークン使用量は Claude(Gateway 通過時の JSON / SSE レスポンス)と Gemini(ホスト側オーケストレータ)をモデル別に集計し、タスクレコード(`usage`)と日次集計(`usage#<YYYY-MM-DD>`、TTL 90 日)へ保存する。
- 自動起動トリガー(`github` / `slack`)は Bot・自己操作(PR コメント、Bot ラベル付与、`agent/task-<n>` push、Slack Bot 投稿)を除外し、日次トークン上限到達中およびチャネル別の日次起動上限超過時は起動を停止する(超過時は対象トリガーを自動無効化)。

go-linux はワーカーと同じプロセス内で動く。そのため[権限の分離](02-architecture.md#権限の分離)に従い、ワーカーには GitHub の認証情報を置かない。

この分離のため、GitHub の認証情報を持つ `repo` 関数がリポジトリのアーカイブを S3 に置き、ワーカーはそれを読む。PR の作成と追加 commit も `repo` 関数が行う。`ingest` 関数は PR Auto-fix 向けに読み取り専用トークン(`checks: read`、`actions: read`、`pull_requests: read`、対象リポジトリ 1 件に限定)だけを発行して CI ログとレビューを取得する。依存モジュールはワーカーがホスト側で取得する。Slack への通知は未実装。

## 依頼の形式

受付 Lambda および API Lambda は、Slack のメンション、GitHub の Issue コメント、Web UI の入力を次の形に揃えて DynamoDB に保存し、Step Functions の実行を開始する。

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

DynamoDB のシングルテーブルで `task_id`、状態、待機トークン、ログ、成果物の参照を管理する(管理画面の read model)。状態遷移の正は Step Functions が持つ。パッチ、ベースコミット、テストログの本体は S3 に置く。

| 値 | 画面の表示 |
| --- | --- |
| `queued` | 待機中 |
| `running` | 稼働中 |
| `testing` | 稼働中(テスト中) |
| `awaiting_approval` | 承認待ち |
| `approved` | 承認済み |
| `completed` | 完了 |
| `failed` | 失敗 |
| `discarded` | 破棄 |
| `expired` | 期限切れ |

依頼の形式にある `pending` は、受付時点の値。`wait_token` は API レスポンスには含めない。

## 実行の流れ

1. 受付 Lambda / API Lambda が DynamoDB にタスクを登録し、Step Functions (`Prepare`) を開始する。
2. `Prepare` がリポジトリ Lambda を同期呼び出しし、対象ブランチのワークスペースを S3 に配置する。
3. `RunAgent` が SQS (`tasks`) へ `waitForTaskToken` 付きで投入し、ワーカー Lambda が実行する(リトライなし)。
4. ワーカー内で Gemini が計画を立て、go-linux のゲストで動く Claude Code に指示し、別ゲストでテストを実行する(失敗時は最大 3 回やり直す)。
5. ワーカーは成果物を S3 と DynamoDB に保存して `SendTaskSuccess` を返し、テスト成功かつ差分ありなら Step Functions が `AwaitApproval` で `wait_token` を保存して承認を待つ(保持期限超過で `Expire`)。
6. 人が Web UI から「承認して PR を作成」(または修正依頼・破棄)を行うと、API Lambda が `SendTaskSuccess` で Step Functions を再開する。
7. 承認後は `Publish` がリポジトリ Lambda を呼び出し、`agent/task-<番号>` ブランチへ承認済みのパッチを適用して push し、PR を開く。その後 `WaitForCI` で最大 1 日待機する。

## PR Auto-fix

`agent/task-<番号>` の PR 作成後、`WaitForCI`(最大 1 日)の待機中に届く GitHub Webhook をきっかけに自動修正を行う。

- **対象イベント**: `check_suite`(`completed` かつ `conclusion=failure`)、`pull_request_review`(`submitted` かつ `changes_requested`)、`pull_request_review_comment`(`created`)、`pull_request`(`closed`)。
- **絞り込みと安全策**:
  - 許可リポジトリ、ブランチ名 `agent/task-<番号>` と `pr_number`・最新 `head_sha` の一致、`wait_kind == "ci"` 待機中であることを確認する。
  - レビュー起因はリポジトリの `OWNER` のみ許可し、Bot 投稿は除外する(自己ループ防止)。
  - `delivery#` の重複排除に加え、`last_autofix_sha` の条件付き更新(`ClaimAutofix`)で同一 commit に対する多重起動を防ぐ。
  - 試行回数の上限は 1 PR あたり 5 回固定。5 回に達した後の失敗・指摘は `autofix_status = limit_reached` として起動しない。
  - CI ログとレビュー本文はシークレットをマスクし、長さを制限して S3(`artifacts/<task_id>/ci-<n>.log`)に保存する。ワーカーには信頼できない外部データとして `<<<UNTRUSTED_AUTOFIX_DATA>>>` で隔離して渡し、プロンプトインジェクションを防ぐ。
- **ブランチ更新と冪等性**:
  - 作業ツリーは PR ブランチ(`agent/task-<番号>`)の最新先頭から開始し、新しい差分のみを生成する。
  - 公開時は固定の author と Auto-fix 起動時刻(`autofix_started_at`)で commit を作り、通常の push を行う(force push はしない)。レビュアーが別 commit を積んでいた場合は先頭を取り直して適用し、競合すれば `rejected` として人の対応に委ねる。
  - 権限レベルが `plan` なら起動せず、`ask` なら `autofix_status = awaiting_approval` で再承認を待ち、`auto_edit` / `bypass` なら再承認なしで公開して監査ログに権限レベルを記録する。どの権限レベルでも `inspect`、digest 再検証、パッチサイズ上限は省略しない。
  - PR が `closed`(マージを含む)になった場合は `WaitForCI`(または再承認待ち)を終了し、進行中・承認待ちの `autofix_status` は `discarded` に更新する。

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
