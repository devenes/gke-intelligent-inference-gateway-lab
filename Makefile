.PHONY: doctor preflight fmt validate test build terraform-plan terraform-apply deploy verify benchmark report

export TF_PLUGIN_CACHE_DIR ?= /tmp/tf-plugin-cache

doctor:
	./scripts/doctor.sh

preflight:
	./scripts/preflight.sh

fmt:
	terraform fmt -recursive infra/terraform
	cd apps/api && gofmt -w .

validate:
	./scripts/validate-manifests.sh
	cd infra/terraform/bootstrap && terraform init -backend=false -input=false >/dev/null && terraform validate
	cd infra/terraform/environments/lab && terraform init -backend=false -input=false >/dev/null && terraform validate
	cd apps/api && go vet ./...
	cd apps/web && pnpm typecheck

test:
	cd apps/api && go test -v -race ./...
	cd apps/web && pnpm test

build:
	cd apps/api && go build -o /tmp/giigl-observer ./cmd/observer && go build -o /tmp/giigl-benchmark ./cmd/benchmark
	cd apps/web && pnpm build

terraform-plan:
	./scripts/terraform-plan.sh

terraform-apply:
	./scripts/terraform-apply.sh

deploy:
	./scripts/build-and-push.sh
	./scripts/deploy.sh

verify:
	./scripts/verify.sh

benchmark:
	./scripts/benchmark.sh

report:
	./scripts/report.sh
