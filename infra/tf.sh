#!/usr/bin/env bash
# Runs terraform on one stack of one environment, after making sure that the
# environment and the account are the expected ones. Use it through the Makefile.
#
#   tf.sh check|plan|apply|output <foundation|data|app> <env>
set -euo pipefail
umask 077

die() {
  echo "stop: $*" >&2
  exit 1
}

infra=$(cd "$(dirname "$0")" && pwd)
command=${1:-}
stack=${2:-}
env=${3:-}

case $command in
check | plan | apply | output) ;;
*) die "unknown command '$command'" ;;
esac
case $stack in
foundation | data | app) ;;
*) die "STACK must be foundation, data or app, not '$stack'" ;;
esac

[[ $env =~ ^[a-z][a-z0-9]{1,9}$ ]] || die "ENV is required (2 to 10 lower case letters or digits)"
config="$infra/env/$env.env"
[[ -f $config ]] || die "$config does not exist; copy env/example.env"

# The file is read, not sourced: it only sets these names.
keys="ENV_NAME AWS_ACCOUNT_ID AWS_REGION GCP_PROJECT_ID GCP_PROJECT_NUMBER CLOUDFLARE_ACCOUNT_ID CLOUDFLARE_ZONE_ID ALLOWED_REPOS"
value() {
  sed -n "s/^$1=//p" "$config" | tail -n 1
}
for k in $keys; do
  [[ -n $(value "$k") ]] || die "$k is not set in $config"
done
[[ $(value ENV_NAME) == "$env" ]] || die "$config is for '$(value ENV_NAME)', not '$env'"

account=$(value AWS_ACCOUNT_ID)
region=$(value AWS_REGION)
for k in AWS_REGION AWS_DEFAULT_REGION; do
  [[ -z ${!k:-} || ${!k} == "$region" ]] || die "$k is ${!k}, but $env is in $region"
done
actual=$(aws sts get-caller-identity --query Account --output text) || die "cannot tell the AWS account; sign in first"
[[ $actual == "$account" ]] || die "signed in to AWS account $actual, but $env is in $account"
export AWS_REGION=$region

# Nothing of the caller's shell or of a stray file may change what is planned.
for k in $(env | sed -n -E 's/^((TF_VAR_|TF_CLI_ARGS)[A-Za-z0-9_]*)=.*/\1/p'); do
  unset "$k"
done
dir="$infra/$stack"
for f in "$dir"/*.tfvars "$dir"/*.tfvars.json; do
  [[ ! -e $f ]] || die "$f would override the environment; remove it"
done
if [[ $stack != data && -z ${CLOUDFLARE_API_TOKEN:-} ]]; then
  die "CLOUDFLARE_API_TOKEN is not set; $stack manages DNS records"
fi

bucket="guardrake-tfstate-$account-$region"
export TF_WORKSPACE=default
export TF_DATA_DIR="$infra/.tfdata/$env/$stack"
export TF_VAR_env=$env TF_VAR_aws_account_id=$account TF_VAR_aws_region=$region
case $stack in
foundation)
  export TF_VAR_gcp_project_id TF_VAR_gcp_project_number TF_VAR_cloudflare_account_id TF_VAR_cloudflare_zone_id
  TF_VAR_gcp_project_id=$(value GCP_PROJECT_ID)
  TF_VAR_gcp_project_number=$(value GCP_PROJECT_NUMBER)
  TF_VAR_cloudflare_account_id=$(value CLOUDFLARE_ACCOUNT_ID)
  TF_VAR_cloudflare_zone_id=$(value CLOUDFLARE_ZONE_ID)
  ;;
data)
  export TF_VAR_state_bucket=$bucket TF_VAR_google_client_id
  # Optional: empty until the OAuth client of Google exists.
  TF_VAR_google_client_id=$(value GOOGLE_CLIENT_ID)
  ;;
app)
  export TF_VAR_state_bucket=$bucket TF_VAR_cloudflare_account_id TF_VAR_allowed_repos TF_VAR_image_tag
  TF_VAR_cloudflare_account_id=$(value CLOUDFLARE_ACCOUNT_ID)
  # ALLOWED_REPOS is a comma separated list of owner/name.
  TF_VAR_allowed_repos="[\"$(value ALLOWED_REPOS | sed 's/,/","/g')\"]"
  TF_VAR_image_tag=${IMAGE_TAG:-$(git -C "$infra/.." rev-parse --short=12 HEAD)}
  # Optional: empty until the GitHub App is registered.
  export TF_VAR_github_app_id
  TF_VAR_github_app_id=$(value GITHUB_APP_ID)
  ;;
esac

if [[ $command == check ]]; then
  echo "ok: $stack of $env, account $account, region $region"
  exit
fi

plan="$infra/.plan/$env/$stack.tfplan"
# What a plan was made of: apply refuses a plan when any of it has changed.
fingerprint() {
  echo "$env $stack $account $region"
  cat "$config" "$dir"/*.tf "$infra/tf.sh" | cksum
}

tf() {
  terraform -chdir="$dir" "$@"
}

tf init -input=false -reconfigure \
  -backend-config="bucket=$bucket" \
  -backend-config="key=$env/$stack.tfstate" \
  -backend-config="region=$region" \
  -backend-config="allowed_account_ids=[\"$account\"]" \
  -backend-config="use_lockfile=true" \
  -backend-config="encrypt=true" >/dev/null

case $command in
plan)
  mkdir -p "$(dirname "$plan")"
  rm -f "$plan" "$plan.of"
  tf plan -input=false -out="$plan"
  fingerprint >"$plan.of"
  echo "apply it with: make apply ENV=$env STACK=$stack"
  ;;
apply)
  [[ -f $plan && -f $plan.of ]] || die "no plan; run make plan ENV=$env STACK=$stack"
  [[ $(fingerprint) == $(cat "$plan.of") ]] || die "the files or the account changed since the plan; plan again"
  tf show "$plan"
  echo "environment: $env  account: $account  region: $region" >&2
  printf 'type "%s" to apply the plan above: ' "$env/$stack" >&2
  read -r answer || die "no answer"
  [[ $answer == "$env/$stack" ]] || die "not confirmed"
  # A plan is applied once, whether or not it succeeds.
  trap 'rm -f "$plan" "$plan.of"' EXIT
  tf apply -input=false "$plan"
  ;;
output)
  tf output
  ;;
esac
