# Whatsblood: everyday commands. `make setup` once, then `make check` and `make run-demo`.
SHELL := /bin/bash
WB_UI_PREFIX ?= $(HOME)/.local/wb-ui
export BLOOD_CC ?= $(WB_UI_PREFIX)/bin/wgpu-clang
export PATH := $(HOME)/.blood/bin:$(PATH)
APP := build/whatsblood

.PHONY: help setup check lint test test-go build run-demo

help:            ## Show this list
	@grep -hE '^[a-z-]+: *.*##' $(MAKEFILE_LIST) | sed -E 's/: *[^#]*## /\t/' | expand -t 14

setup:           ## Fetch what the window library needs on Linux (about 20 s, no root)
	tools/linux-ui-setup.sh "$(WB_UI_PREFIX)"

# How many parts of the gate run side by side.
JOBS ?= 3

check:           ## The gate: blood check, lint and all tests, Go's too
	blood check
	@$(MAKE) --no-print-directory -j$(JOBS) -O lint test test-go
	@echo "OK: check, lint and tests passed, next: make run-demo"

lint:            ## Only the linter
	blood lint

test:            ## Only the tests
	blood test --all-reaching

test-go:         ## Only the tests of the fake server
	cd tools/fakeserver && go vet ./... && JOBS=$(JOBS) ./test.sh

$(BLOOD_CC):
	@$(MAKE) --no-print-directory setup

build: | $(BLOOD_CC)  ## Build the release program into build/
	@mkdir -p build
	blood build wb_app.main -o $(APP)

run-demo: build  ## Start the window with made-up chats (no account, no network)
	$(APP) --demo
