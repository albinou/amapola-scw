SHELL := /bin/bash

FUNCTIONS_DIR := functions
FUNCTION      ?= amapola-events
FUNCTION_DIR  := $(FUNCTIONS_DIR)/$(FUNCTION)
INFRA_DIR     := infra

.PHONY: help test vet fmt validate dsl-validate plan apply destroy output dev clean

help:
	@echo "Targets:"
	@echo "  test          Run Go tests for every function"
	@echo "  vet           Run go vet for every function"
	@echo "  fmt           Format Go and OpenTofu files"
	@echo "  dsl-validate  Validate the Data Orchestrator workflow DSL against the Open Workflow Specification"
	@echo "  validate      dsl-validate + tofu init -backend=false + validate"
	@echo "  plan          test + dsl-validate + tofu plan"
	@echo "  apply         test + dsl-validate + tofu apply"
	@echo "  destroy       tofu destroy"
	@echo "  output        Show tofu outputs"
	@echo "  dev           Run FUNCTION locally on :8080 (default: amapola-events)"
	@echo "  clean         Remove generated zips"

test:
	@for dir in $(FUNCTIONS_DIR)/*/; do \
		echo "==> $$dir"; \
		(cd "$$dir" && go test ./...) || exit 1; \
	done

vet:
	@for dir in $(FUNCTIONS_DIR)/*/; do \
		echo "==> $$dir"; \
		(cd "$$dir" && go vet ./...) || exit 1; \
	done

fmt:
	@for dir in $(FUNCTIONS_DIR)/*/; do \
		(cd "$$dir" && go fmt ./...) || exit 1; \
	done
	tofu -chdir=$(INFRA_DIR) fmt

# Validate the Data Orchestrator workflow DSL against the vendored Open
# Workflow Specification schema. Needs python3 + PyYAML + jsonschema.
dsl-validate:
	python3 $(INFRA_DIR)/scripts/dsl-validate.py

validate: dsl-validate
	tofu -chdir=$(INFRA_DIR) init -backend=false
	tofu -chdir=$(INFRA_DIR) validate

plan: test dsl-validate
	tofu -chdir=$(INFRA_DIR) plan

apply: test dsl-validate
	tofu -chdir=$(INFRA_DIR) apply

destroy:
	tofu -chdir=$(INFRA_DIR) destroy

output:
	tofu -chdir=$(INFRA_DIR) output

dev:
	cd $(FUNCTION_DIR) && go run ./cmd/dev

clean:
	rm -rf $(INFRA_DIR)/.build
