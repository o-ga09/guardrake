# インフラ(Terraform)

## スタックと State

State は S3 バケット `guardrake-tfstate-<アカウント ID>-<リージョン>` に、キー `<env>/<スタック>.tfstate` で 3 つに分けて置きます。

| スタック | 持つもの |
| --- | --- |
| `foundation` | ECR、Lambda の実行ロール、AWS の outbound identity federation、Google Cloud の Workload Identity、ACM 証明書と検証用の DNS レコード |
| `data` | DynamoDB、S3(成果物)、SQS と DLQ |
| `app` | Lambda(受付、ワーカー)、API Gateway、`guardrake.o-ga09.com` の DNS レコード、ロググループ、ロールの権限 |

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

値をシェルの履歴に残さないよう、ファイルから読みます。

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

同時実行の予約(既定 3)は、アカウントの Lambda 同時実行数の上限に、予約していない分が 100 以上残る必要があります。上限が小さいアカウントでは apply が失敗するので、上限の引き上げを申請してください。

## 依頼の受け口

| パス | 認証 | 依頼になるもの |
| --- | --- | --- |
| `POST /webhooks/github` | Webhook の署名 | Issue に `guardrake` ラベルを付ける。Issue に `/guardrake <依頼>` とコメントする(OWNER / MEMBER / COLLABORATOR のみ) |
| `POST /webhooks/slack` | Slack の署名 | `@アプリ owner/repo[@branch] <依頼>` のメンション |
| `POST /tasks` | IAM(SigV4) | `{"repo", "branch", "prompt", "timeout_minutes"}` |

どれも `ALLOWED_REPOS` のリポジトリだけを受け付けます。

## ワークスペース

ワーカーは `s3://<成果物のバケット>/workspaces/<task_id>.tar.gz`(`git archive --format=tar.gz` の出力)を読みます。**これを置く処理はまだありません。** 置かれていないタスクは `failed` になります。
