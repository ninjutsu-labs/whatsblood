# Whatsblood: everyday commands. `make setup` once, then `make check` and `make run-demo`.
SHELL := /bin/bash
WB_UI_PREFIX ?= $(HOME)/.local/wb-ui
export BLOOD_CC ?= $(WB_UI_PREFIX)/bin/wgpu-clang
export PATH := $(HOME)/.blood/bin:$(PATH)
APP := build/whatsblood

.PHONY: help setup check lint numbers test test-go build run-demo try-desktop web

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
	blood run wb_page.main -- . --check

numbers:         ## Count docs/features.md again, for README.md and the web page
	blood run wb_page.main -- .

test:            ## Only the tests
	blood test --all-reaching

test-go:         ## Only the tests of the fake server
	cd tools/fakeserver && go vet ./... && JOBS=$(JOBS) ./test.sh

$(BLOOD_CC):
	@$(MAKE) --no-print-directory setup

build: | $(BLOOD_CC)  ## Build the release program into build/
	@mkdir -p build
	blood build wb_app.main -o $(APP)

try-desktop: build | $(BLOOD_CC)  ## Notifications and dialogs with made-up services on a real message bus (needs Xvfb, python3-dbus, python3-gi)
	blood build wb_desktop.demo.main -o build/desktop-demo
	dbus-run-session -- /usr/bin/python3 libs/wb_desktop/live_test.py build/desktop-demo
	dbus-run-session -- /usr/bin/python3 tools/notify_test.py $(APP)

run-demo: build  ## Start the window with made-up chats (no account, no network)
	$(APP) --demo

web:             ## The web page with the demo in it, into build/site, and a try in a real browser (needs lld, node and Chrome)
	tools/web/build.sh
	node tools/web/try.mjs
