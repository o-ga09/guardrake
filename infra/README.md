# インフラ(Terraform)

## スタックと State

State は S3 バケット `guardrake-tfstate-<アカウント ID>-<リージョン>` に、キー `<env>/<スタック>.tfstate` で 3 つに分けて置きます。

| スタック | 持つもの |
| --- | --- |
| `foundation` | ECR、Lambda の実行ロール、AWS の outbound identity federation、Google Cloud の Workload Identity、ACM 証明書(API と画面)と検証用の DNS レコード |
| `data` | DynamoDB、S3(成果物)、SQS(タスク)と DLQ、Cognito のユーザープール |
| `app` | Lambda(受付、ワーカー、画面の API、リポジトリの操作、Claude のログイン)、Step Functions、API Gateway、画面の S3 と CloudFront、DNS レコード、ロググループ、ロールの権限 |

依存は `app` → `data` → `foundation` の向きだけです(`app` は `foundation` の出力も読みます)。下のスタックは上のスタックを参照しません。適用は `foundation`、`data`、`app` の順、削除する場合は逆順です。

## 安全装置

`make plan` / `make apply` は `tf.sh` を通り、次の場合に止まります。

- `ENV` をコマンドラインで指定していない、`env/<ENV>.env` がない、ファイルの `ENV_NAME` が違う
- サインイン中の AWS アカウントが `AWS_ACCOUNT_ID` と違う、`AWS_REGION` / `AWS_DEFAULT_REGION` が違う
- スタックに `*.tfvars` が置かれている(シェルの `TF_VAR_*` と `TF_CLI_ARGS*` は取り除く)
- `foundation` と `app` で `CLOUDFLARE_API_TOKEN` がない
- `apply` で保存済みの plan がない、plan の後に設定や `.tf` が変わった、確認に `<env>/<スタック>` と入力しなかった

Terraform 側でも、AWS アカウント(provider と backend の `allowed_account_ids`)、Google Cloud のプロジェクト番号、Cloudflare のゾーン名とアカウントを確かめます。`destroy` のターゲットはありません。DynamoDB と S3 は `prevent_destroy` です。

## 初回の手順

### 0. 準備

- AWS にサインインする。
- Google Cloud: `gcloud auth application-default login`
- Google Cloud 側で Cloud Resource Manager API を有効にしておく(プロジェクト番号の確認に使う)。
- AWS アカウントで outbound identity federation を有効化済みの場合は、`foundation` に `aws_iam_outbound_web_identity_federation.this` を import する。
- Cloudflare: `o-ga09.com` の DNS 編集とゾーン読み取りだけを持つ API トークンを作り、`export CLOUDFLARE_API_TOKEN=...`
- `cp infra/env/example.env infra/env/prod.env` を作って値を埋める(git の管理外)。

### 1. State のバケットを作る(1 回だけ)

```sh
ACCOUNT=<アカウント ID>; BUCKET="guardrake-tfstate-$ACCOUNT-ap-northeast-1"
aws s3api create-bucket --bucket "$BUCKET" --region ap-northeast-1 \
  --create-bucket-configuration LocationConstraint=ap-northeast-1
aws s3api put-bucket-versioning --bucket "$BUCKET" --versioning-configuration Status=Enabled
aws s3api put-public-access-block --bucket "$BUCKET" --public-access-block-configuration \
  BlockPublicAcls=true,IgnorePublicAcls=true,BlockPublicPolicy=true,RestrictPublicBuckets=true
```

### 2. foundation と data

```sh
make plan  ENV=prod STACK=foundation
make apply ENV=prod STACK=foundation
make plan  ENV=prod STACK=data
make apply ENV=prod STACK=data
```

### 3. 署名の検証に使うシークレット

値をシェルの履歴に残さないよう、ファイルから読みます。GitHub の Webhook はリポジトリ設定（`POST /webhooks/github`）に作り、購読イベントは Issues / Issue comments に加えて、PR Auto-fix 用の `check_suite`（Check suites）・`pull_request_review`（Pull request reviews）・`pull_request_review_comment`（Pull request review comments）・`pull_request`（Pull requests）を有効にします。

```sh
aws ssm put-parameter --type SecureString --name /guardrake/prod/github-webhook-secret --value file://<ファイル>
aws ssm put-parameter --type SecureString --name /guardrake/prod/slack-signing-secret --value file://<ファイル>
```

### 4. イメージ

タグはコミットの先頭 12 桁です。`app` の plan は、`HEAD`(または `IMAGE_TAG`)のイメージが ECR にあることを前提にします。コミットしていない変更がない状態で実行してください。

```sh
ACCOUNT=<アカウント ID>; REGISTRY="$ACCOUNT.dkr.ecr.ap-northeast-1.amazonaws.com"
IMAGE="$REGISTRY/guardrake-prod:$(git rev-parse --short=12 HEAD)"
aws ecr get-login-password --region ap-northeast-1 | docker login --username AWS --password-stdin "$REGISTRY"
docker build --platform linux/arm64 --provenance=false -t "$IMAGE" backend
docker push "$IMAGE"
```

### 5. app

```sh
make plan  ENV=prod STACK=app
make apply ENV=prod STACK=app
```

タスクの同時実行数(既定 3)は、SQS のイベントソースで抑えます。Lambda の予約済み同時実行数は、既定では取りません(新しいアカウントの上限は 10 で、Lambda は予約していない分を 10 以上残すため、予約すると apply が失敗します)。上限を「10 + 同時実行数」以上に引き上げたら、`reserve_worker_concurrency` を `true` にして予約もかけてください。

### 6. 画面の配置

`config.json`(接続先)は `app` の apply が置きます。画面のファイルは、次の手順でアップロードします。バケット名とディストリビューション ID は `make output ENV=prod STACK=app` の `web_bucket` と `web_distribution_id` です。

```sh
cd web
pnpm install --frozen-lockfile && pnpm build
aws s3 sync out "s3://<web_bucket>" --delete --exclude config.json --exclude "_next/static/*" --cache-control no-cache
aws s3 sync out/_next/static "s3://<web_bucket>/_next/static" --cache-control "public,max-age=31536000,immutable"
aws cloudfront create-invalidation --distribution-id <web_distribution_id> --paths "/*"
```

画面は `https://app.guardrake.o-ga09.com` です。

### 7. ユーザーの作成

自分で登録する画面はありません。ユーザープール ID は、`make output ENV=prod STACK=data` の `user_pool.issuer` の末尾です。仮パスワードはメールで届き、初回のサインインで認証アプリ(TOTP)を登録します。

```sh
aws cognito-idp admin-create-user --user-pool-id <ID> --username <名前> \
  --user-attributes Name=email,Value=<メールアドレス> Name=email_verified,Value=true
aws cognito-idp admin-add-user-to-group --user-pool-id <ID> --username <名前> --group-name admin
```

| グループ | できること |
| --- | --- |
| `admin` | すべて |
| `approver` | 依頼、承認、再試行、破棄 |
| `viewer` | 閲覧 |

どのグループにも入っていないユーザーは、API がすべて 403 にします。Google でサインインしたユーザーは初回のサインインでプールに自動で作られるため、グループに入れることが入室の条件です。

### 8. GitHub App

登録するまで、タスクは「the GitHub App is not registered」で失敗します。

1. GitHub App を作る。Repository permissions は次を設定する（App 自体の Webhook は使わず、リポジトリ側の Webhook を手順 3 のシークレットで使う）。
   - **Contents**: Read and write
   - **Pull requests**: Read and write（PR の作成とレビューの読み取り）
   - **Checks**: Read-only（PR Auto-fix の CI 失敗チェック取得）
   - **Actions**: Read-only（PR Auto-fix の CI ログ取得）
2. 対象のリポジトリにインストールする。
3. 秘密鍵を作り、`aws ssm put-parameter --type SecureString --name /guardrake/prod/github-app-private-key --value file://<ファイル>` で登録する。鍵を読めるのは `repo` 関数と、CI ログ・レビューの読み取り専用トークンだけを発行する `ingest` 関数に限られ、サンドボックスを動かす `worker` は持ちません。
4. `infra/env/prod.env` の `GITHUB_APP_ID` に App ID を書き、`app` を plan、apply する。

### 9. Claude のログイン

画面の「連携」で、管理者が「ログインする」を押し、認可ページのコードを貼り付けます。トークンは `/guardrake/prod/claude-token` に保存されます(有効期間 1 年)。ログインするまで、タスクは失敗します。

既存の環境に適用する場合は、ログイン関数のロールを作るため `foundation` を先に適用します。

### 10. Google でのサインイン(任意)

1. Google Cloud で OAuth クライアント(ウェブ アプリケーション)を作る。承認済みのリダイレクト URI は `<data の user_pool.domain>/oauth2/idpresponse`。
2. シークレットを `aws ssm put-parameter --type SecureString --name /guardrake/prod/google-client-secret --value file://<ファイル>` で登録する。
3. `infra/env/prod.env` の `GOOGLE_CLIENT_ID` に ID を書き、`data`、`app` の順に plan、apply する。画面の `config.json` に `identityProvider` が入り、ログイン画面のボタンが Google へ直接移る。`picture` は ID トークンに入り、ユーザーのアイコンになる。
4. 初回のサインインの後、`admin-add-user-to-group` でそのユーザー(`Google_<sub>`)をグループに入れる。入れるまでは 403 になる。

## 依頼の受け口

| パス | 認証 | 依頼になるもの |
| --- | --- | --- |
| `POST /webhooks/github` | Webhook の署名 | Issue に `guardrake` ラベルを付ける。Issue に `/guardrake <依頼>` とコメントする(OWNER / MEMBER / COLLABORATOR のみ) |
| `POST /webhooks/github` (PR Auto-fix) | Webhook の署名 | `agent/task-<番号>` の PR で CI が失敗(`check_suite` の `failure`)、または OWNER がレビュー指摘(`pull_request_review` の `changes_requested` / `pull_request_review_comment`、Bot 投稿は除外)。1 PR 最大 5 回まで。PR が `closed` になると待機を終了 |
| `POST /webhooks/slack` | Slack の署名 | `@アプリ owner/repo[@branch] <依頼>` のメンション |
| `POST /tasks` ほか画面の API | Cognito のアクセストークン | 画面からの依頼と操作 |

どれも `ALLOWED_REPOS` のリポジトリだけを受け付けます。

## タスクの流れ

1. 受付か画面の API が DynamoDB にタスクを登録し、Step Functions (`Prepare`) を開始する。
2. Step Functions が `repo` 関数を同期呼び出しし、対象ブランチのコミットを `git archive` して `s3://<成果物のバケット>/workspaces/<task_id>.tar.gz` に置く。
3. Step Functions がタスクの SQS (`waitForTaskToken`) へ投入し、ワーカーが実行して差分とログを `artifacts/<task_id>/` に保存し、`SendTaskSuccess` で結果を返す。
4. テスト成功かつ差分ありなら Step Functions が `AwaitApproval` で承認を待ち、画面で承認すると `repo` 関数が差分を検査して `agent/task-<番号>` に push・PR 作成する。
5. PR 作成後は `WaitForCI` で最大 1 日待機し、CI 失敗や OWNER のレビュー指摘が届くと `ingest` がログを S3 に保存して `SendTaskSuccess` で Auto-fix を再開する。

差分は、表示したもののハッシュと一致する場合だけ承認できます。`.github/workflows/`、シークレットらしいファイル、リンク、サブモジュール、バイナリ、禁止したパスを含む差分は拒否します。
