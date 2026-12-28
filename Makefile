# CI runs these targets, and reads the golangci-lint version from here.

GOLANGCI_LINT_VERSION := v2.16.0
GOVULNCHECK_VERSION := v1.11.0

# An installed golangci-lint of another version can pass where CI fails, so use it only at the pinned version.
INSTALLED_GOLANGCI_LINT := $(shell command -v golangci-lint 2>/dev/null)
ifneq ($(INSTALLED_GOLANGCI_LINT),)
  ifneq ($(shell $(INSTALLED_GOLANGCI_LINT) version --short 2>/dev/null),$(GOLANGCI_LINT_VERSION:v%=%))
    INSTALLED_GOLANGCI_LINT :=
  endif
endif
GOLANGCI_LINT := $(or $(INSTALLED_GOLANGCI_LINT),go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION))

.PHONY: check pins lint vuln test build golangci-lint-version

check: pins lint vuln test build

pins:
	sh scripts/check-action-pins.sh

lint:
	$(GOLANGCI_LINT) run ./...

vuln:
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

test:
	go test ./...

build:
	go build ./...

golangci-lint-version:
	@echo $(GOLANGCI_LINT_VERSION)
