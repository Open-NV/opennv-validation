GO ?= go
GO_TOOLCHAIN ?= $(shell awk '/^toolchain / { print $$2 }' backend/go.mod)
NPM ?= npm
SYSTEM_PYTHON ?= python3
PYTHON ?= executor/.venv/bin/python
GO_TEST_FLAGS ?=
OUTPUTFSM_PACK_ROOT ?= ../outputfsm-packs

.PHONY: bootstrap audit-tools check backend-check web-check executor-check web-e2e audit clean

bootstrap:
	cd backend && $(GO) mod download
	cd web && $(NPM) ci
	$(SYSTEM_PYTHON) -m venv executor/.venv
	$(PYTHON) -m pip install -e './executor[test]'

audit-tools:
	$(PYTHON) -m pip install pip-audit

backend-check:
	@files="$$(find backend -type f -name '*.go' -exec gofmt -l {} +)"; \
		test -z "$$files" || { echo "gofmt required:"; echo "$$files"; exit 1; }
	cd backend && GOTOOLCHAIN=$(GO_TOOLCHAIN) $(GO) mod verify
	cd backend && GOTOOLCHAIN=$(GO_TOOLCHAIN) $(GO) vet ./...
	cd backend && GOTOOLCHAIN=$(GO_TOOLCHAIN) $(GO) test $(GO_TEST_FLAGS) ./...
	cd backend && mkdir -p .cache && GOTOOLCHAIN=$(GO_TOOLCHAIN) $(GO) build -o .cache/opennv-validation ./cmd/server

web-check:
	cd web && $(NPM) run lint
	cd web && $(NPM) run typecheck
	cd web && $(NPM) test
	cd web && $(NPM) run build

executor-check:
	@test -f "$(OUTPUTFSM_PACK_ROOT)/catalog/index.yaml" || { \
		echo "OUTPUTFSM_PACK_ROOT must point to an outputfsm-packs checkout"; exit 2; }
	$(PYTHON) -m ruff format --check executor/src executor/tests
	$(PYTHON) -m ruff check executor/src executor/tests
	OUTPUTFSM_PACK_ROOT="$(abspath $(OUTPUTFSM_PACK_ROOT))" $(PYTHON) -m pytest executor/tests
	$(PYTHON) -m pip check

check: backend-check web-check executor-check

web-e2e:
	cd web && $(NPM) exec playwright -- install chromium
	cd web && $(NPM) run test:e2e

audit:
	cd web && $(NPM) audit --audit-level=high
	$(PYTHON) -m pip_audit ./executor --strict --ignore-vuln PYSEC-2026-2858
	cd backend && GOTOOLCHAIN=$(GO_TOOLCHAIN) $(GO) run golang.org/x/vuln/cmd/govulncheck@latest ./...

clean:
	rm -f backend/opennv-validation backend/server backend/coverage.out backend/coverage.html
	rm -rf backend/.cache
	rm -rf web/dist web/coverage web/test-results web/playwright-report web/blob-report
