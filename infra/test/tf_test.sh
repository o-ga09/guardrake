#!/usr/bin/env bash
# Tests the guards of infra/tf.sh with stand-ins for aws and terraform: nothing
# outside a temporary directory is touched.
set -euo pipefail

here=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -r "$tmp"' EXIT
mkdir -p "$tmp/bin" "$tmp/infra/env" "$tmp/infra/foundation" "$tmp/infra/data" "$tmp/infra/app"
cp "$here/tf.sh" "$tmp/infra/"
echo '# stack' >"$tmp/infra/data/main.tf"

cat >"$tmp/bin/aws" <<'STUB'
#!/usr/bin/env bash
echo "${FAKE_ACCOUNT:-111111111111}"
STUB
cat >"$tmp/bin/terraform" <<'STUB'
#!/usr/bin/env bash
echo "$* [var=${TF_VAR_aws_account_id:-} extra=${TF_VAR_extra:-}]" >>"$FAKE_LOG"
for a in "$@"; do
  case $a in -out=*) echo plan >"${a#-out=}" ;; esac
done
STUB
chmod +x "$tmp/bin/aws" "$tmp/bin/terraform"

config() {
  cat >"$tmp/infra/env/prod.env" <<CONF
# comment
ENV_NAME=${1:-prod}
AWS_ACCOUNT_ID=111111111111
AWS_REGION=ap-northeast-1
GCP_PROJECT_ID=p
GCP_PROJECT_NUMBER=1
CLOUDFLARE_ACCOUNT_ID=c
CLOUDFLARE_ZONE_ID=z
ALLOWED_REPOS=o/r
CONF
}

export FAKE_LOG="$tmp/log" PATH="$tmp/bin:$PATH" TF_VAR_extra=stray
unset AWS_REGION AWS_DEFAULT_REGION CLOUDFLARE_API_TOKEN
tf() { "$tmp/infra/tf.sh" "$@"; }

failed=0
fail() {
  echo "FAIL: $*"
  failed=1
}
# expect <ok|stop> <name> <command...>
expect() {
  local want=$1 name=$2 got=ok
  shift 2
  : >"$FAKE_LOG"
  "$@" >"$tmp/out" 2>&1 || got=stop
  if [[ $got != "$want" ]]; then
    fail "$name: $got, want $want"
    sed 's/^/  /' "$tmp/out"
  elif [[ $want == stop ]] && grep -q '^-chdir=[^ ]* apply' "$FAKE_LOG"; then
    fail "$name: applied"
  fi
}

config
expect ok "plan" tf plan data prod
grep -q 'key=prod/data.tfstate' "$FAKE_LOG" || fail "state key"
grep -q 'var=111111111111 extra=\]' "$FAKE_LOG" || fail "variables of the caller reached terraform"
expect stop "apply without the right answer" tf apply data prod <<<"yes"
expect ok "apply" tf apply data prod <<<"prod/data"
expect stop "apply twice" tf apply data prod <<<"prod/data"

expect ok "plan again" tf plan data prod
expect stop "another account" env FAKE_ACCOUNT=222222222222 "$tmp/infra/tf.sh" apply data prod <<<"prod/data"
expect stop "another region" env AWS_REGION=us-east-1 "$tmp/infra/tf.sh" plan data prod
echo '# changed' >>"$tmp/infra/data/main.tf"
expect stop "changed since the plan" tf apply data prod <<<"prod/data"

expect stop "unknown stack" tf plan nothing prod
expect stop "no environment" tf plan data ""
expect stop "environment without a file" tf plan data dev
config dev
expect stop "file of another environment" tf plan data prod
config
expect stop "no Cloudflare token" tf plan app prod
touch "$tmp/infra/data/terraform.tfvars"
expect stop "tfvars in the stack" tf plan data prod

[[ $failed == 0 ]] && echo "ok: tf.sh"
exit "$failed"
