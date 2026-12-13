# Terraform of infra/. Every target that touches an account goes through
# infra/tf.sh, which stops when ENV or the account is not the expected one.
# There is no destroy target on purpose.
.PHONY: help check plan apply output test lint-infra

STACKS := foundation data app

# ENV has no default and is not taken from the shell.
require-env = $(if $(filter command line,$(origin ENV)),,$(error give ENV on the command line, e.g. make $@ ENV=prod STACK=data))

help:
	@echo "make plan      ENV=prod STACK=data   STACK is one of: $(STACKS)"
	@echo "make apply     ENV=prod STACK=data   applies the plan made by make plan"
	@echo "make check     ENV=prod STACK=data   only the guards"
	@echo "make output    ENV=prod STACK=app"
	@echo "make test                            tests of the backend and of the guards"
	@echo "make lint-infra                      terraform fmt and validate, no account needed"

check plan apply output:
	$(require-env)
	@infra/tf.sh $@ "$(STACK)" "$(ENV)"

test:
	cd backend && go vet ./... && go test ./...
	infra/test/tf_test.sh

lint-infra:
	terraform fmt -check -recursive infra
	@for s in $(STACKS); do \
		export TF_DATA_DIR=$(CURDIR)/infra/.tfdata/validate/$$s; \
		terraform -chdir=infra/$$s init -backend=false -input=false >/dev/null && \
		terraform -chdir=infra/$$s validate || exit 1; \
	done
