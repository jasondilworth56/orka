# Keep these targets and the tool versions in step with .github/workflows/ci.yml.

GOLANGCI_LINT_VERSION := v2.16.0
GOVULNCHECK_VERSION := v1.11.0

# Prefers an installed golangci-lint, so that a checkout without one still gets the real check.
GOLANGCI_LINT := $(shell command -v golangci-lint 2>/dev/null || \
	echo go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION))

.PHONY: check lint vuln test build

check: lint vuln test build

lint:
	@unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then \
		echo "These files are not gofmt-formatted:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi
	go vet ./...
	$(GOLANGCI_LINT) run ./...

vuln:
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

test:
	go test ./...

build:
	go build ./...
