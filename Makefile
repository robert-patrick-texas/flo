# make help lists what there is. Run `make check` before you hand over, and `make web-check` when you
# changed the web pages. CI runs the same.
SHELL := /bin/bash
.SHELLFLAGS := -euo pipefail -c

# For the tests with a database. LANE is a name for the run and its containers. Two runs at once need a name and a port each:
# make test-db LANE=store PORT=19110
LANE ?= foundation
PORT ?= 19100
# Which tests: make test RUN=TestSpan PKG=./internal/model
PKG ?= ./...
RUN ?=
# The race detector makes the Go tests up to six times slower. RACE= leaves it out, as GitHub does for a push. Each night it is on there too.
RACE ?= -race
# Arguments of playwright test: make web-e2e E2E=start
E2E ?=

export CGO_ENABLED ?= 0
TOOL := go tool -modfile=tools/build.mod
# value: make leaves the text as it is typed. Else it reads $$| in a pattern as a variable, no test runs, and all looks right.
# A test that starts a program reads this, so Go never takes its result from the cache: the cache does not see what a program was built from.
export FLO_TEST_NOW := $(shell date +%s%N)
GOTEST = go test $(if $(value RUN),-run '$(value RUN)')
WEB := npm --prefix web run --silent
WITH_DATABASES := tools/with-databases.sh
# So many tests of a package run at once. They wait for the databases most of the time, and not for the processors.
PARALLEL ?= $(shell n=$$(( $$(nproc) * 2 )); echo $$(( n < 24 ? n : 24 )))
CH_MEMORY ?= 24g
CH_CPUS ?= 32

.PHONY: help
help: ## This list
	@awk -F ':.*## ' '/^[a-z0-9-]+:.*## / { printf "  %-14s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

.PHONY: ready ready-test
ready: ## Before a push: what the change since origin/main needs, side by side. ALL=1 runs every part, and nothing from the cache. LIST=1 only says what would run
	@uv run --no-project --python 3.15 tools/ready/ready.py $(if $(ALL),--all) $(if $(LIST),--list)

.PHONY: night night-speed
night: ## Everything, with the race detector and nothing from the cache, and what GitHub does not run. Then make night-speed, alone on the host
	@code=0; uv run --no-project --python 3.15 tools/ready/ready.py --night || code=1; \
		$(MAKE) --no-print-directory load-small LANE=night PORT=19760 RUN='TestPT03|TestPT07' || code=1; exit $$code

night-speed: ## The speed of the pages, PT-06, with a small history. Alone on the host
	$(MAKE) --no-print-directory load-small LANE=night-speed PORT=19770 RUN=TestPT06Pages

ready-test: ## The tool that chooses
	uv run --no-project --python 3.15 --with pytest pytest -q -p no:cacheprovider --import-mode=importlib tools/ready

.PHONY: check lint fmt-check vet staticcheck vuln size shellcheck openapi-check
check: lint test ## All checks of the Go code

lint: fmt-check vet staticcheck size shellcheck openapi-check vuln ## The same without the tests. vuln needs the Internet

fmt-check:
	@files=$$(gofmt -l $$(git ls-files -co --exclude-standard '*.go')); [ -z "$$files" ] || { echo "run gofmt -w on: $$files" >&2; exit 1; }

vet:
	go vet ./...
	go vet -tags e2e,load ./tests/...

staticcheck:
	$(TOOL) staticcheck ./...

vuln:
	$(TOOL) govulncheck ./...

size:
	go run ./tools/checksize

shellcheck:
	@git ls-files -co --exclude-standard -z '*.sh' | xargs -0r shellcheck

# The joined document and the types must be what the parts of the contract give.
openapi-check:
	go run ./tools/openapi -out bin/openapi.json
	@cmp bin/openapi.json contract/openapi.json || { echo "run make openapi" >&2; exit 1; }
	$(TOOL) oapi-codegen -config tools/openapi/types.yaml -o bin/types.gen.txt bin/openapi-for-go.json
	@cmp bin/types.gen.txt internal/apitypes/types.gen.go || { echo "run make openapi" >&2; exit 1; }

.PHONY: test test-db e2e outage load load-small load-pages
test: ## Go tests with the race detector, without a database. PKG= and RUN= choose some
	CGO_ENABLED=1 $(GOTEST) $(RACE) $(PKG)

test-db: ## The same with a PostgreSQL and a ClickHouse of its own, both in memory. DISK=1 keeps ClickHouse on the disk. For two runs at once, give each a name and a port: LANE=store PORT=19110
	CGO_ENABLED=1 $(WITH_DATABASES) $(if $(DISK),,--memory) $(LANE) $(PORT) $(CH_MEMORY) $(CH_CPUS) $(GOTEST) $(RACE) -parallel $(PARALLEL) -timeout 50m $(PKG)

e2e: build ## The whole of flo with generated flows: PT-01, PT-02, PT-04, PT-05, PT-11, PT-12. ClickHouse is away for FLO_TEST_OUTAGE (1m). FLO_TEST_SLOW=1 adds the case that takes 9 minutes
	+@$(MAKE) --no-print-directory -j2 --output-sync=target $(if $(value RUN),e2e-stops,e2e-stops e2e-others)

# The tests that stop ClickHouse have one of their own, so the others go on beside them. With RUN= there is one run.
E2E_STOPS := TestPT05Outage|TestADamagedFileOfTheSpool
E2E_TEST = go test -tags e2e -timeout 60m -count 1 -v -parallel $(PARALLEL) $(if $(value RUN),-run '$(value RUN)')
.PHONY: e2e-stops e2e-others
e2e-stops: export FLO_TEST_OUTAGE ?= 1m
e2e-stops:
	FLO_TEST_CONTAINER=flo-$(LANE)-e2e-stops-ch $(WITH_DATABASES) $(LANE)-e2e-stops $(PORT) 32g 16 $(E2E_TEST) $(if $(value RUN),,-run '$(E2E_STOPS)') ./tests/e2e/
e2e-others:
	$(WITH_DATABASES) $(LANE)-e2e $$(( $(PORT) + 1 )) 48g 32 $(E2E_TEST) -skip '$(E2E_STOPS)' ./tests/e2e/

outage: ## PT-05 for the store alone: ClickHouse is killed 20 times, and then stops for FLO_TEST_OUTAGE (10m). And it is killed in each step of a rebuild, and 20 times while flo counts servers, Host pairs and tunnels. Then the clean-up on a real disk of 500 MB that fills
	FLO_TEST_CONTAINER=flo-$(LANE)-outage-ch CGO_ENABLED=1 $(WITH_DATABASES) $(LANE)-outage $(PORT) 8g 8 \
		go test -race -timeout 60m -count 1 -p 1 -v -run 'TestAServerThatIsKilled|TestADamagedPart' ./internal/chstore ./internal/jobs/rebuild ./internal/jobs/servercount
	FLO_TEST_SMALL_DISK=$$(( $(PORT) + 1 )) CGO_ENABLED=1 go test -race -count 1 -v -run TestASmallDisk ./internal/chstore

# Its folders are on the disk, and not in /tmp: the spool of flod must meet a real disk. Go looks into no folder with a dot.
load: build ## Load: PT-03, PT-06, PT-07. Hours, alone on the host. FLO_LOAD_* make it smaller: docs/development/testing.md
	mkdir -p bin/.tmp
	FLO_LOAD_REPORT=$${FLO_LOAD_REPORT:-$(CURDIR)/bin/load.json} TMPDIR=$(CURDIR)/bin/.tmp FLO_TEST_CONTAINER=flo-$(LANE)-load-ch \
		$(WITH_DATABASES) $(LANE)-load $(PORT) 64g 32 $(GOTEST) -tags load -timeout 6h -count 1 -v ./tests/load/

# FLO_LOAD_BURST_SECONDS=0 leaves out the burst, the longest part.
load-small: export FLO_LOAD_RATE ?= 20000
load-small: export FLO_LOAD_SECONDS ?= 60
load-small: export FLO_LOAD_BURST_RATE ?= 50000
load-small: export FLO_LOAD_BURST_SECONDS ?= 60
load-small: export FLO_LOAD_HISTORY ?= 20000000
load-small: export FLO_LOAD_PEOPLE ?= 5
load-small: load ## The same, small: 20 minutes, or RUN=TestPT06Pages for one. It tries the tests, and proves nothing

load-pages: web-build build ## Write tests/load/pages.json new: what each page asks, taken from the pages in a browser
	web/e2e-load/run.sh

.PHONY: build openapi config-docs
build: ## The programs, in bin/
	go build -trimpath -o bin/ ./cmd/... ./tools/mockapi

openapi: web/node_modules/.package-lock.json ## Join the parts of the API contract, and make the Go and web types
	go run ./tools/openapi
	$(TOOL) oapi-codegen -config tools/openapi/types.yaml -o internal/apitypes/types.gen.go bin/openapi-for-go.json
	$(WEB) types

config-docs: ## Make the page of options from internal/config/options.toml
	go run ./tools/configdocs

web/node_modules/.package-lock.json: web/package.json web/package-lock.json
	npm --prefix web ci --ignore-scripts
	@touch $@

.PHONY: web-check web-static web-build web-e2e mock
web-check: web-static ## All checks of the web pages but the browser tests
	$(WEB) build

# Without the build, so that browser tests can run beside it: they read web/build.
web-static: web/node_modules/.package-lock.json
	$(WEB) lint
	$(WEB) check
	$(WEB) format:check
	$(WEB) test
	$(WEB) types:check
	$(WEB) licenses

web-build: web/node_modules/.package-lock.json ## The web pages, in web/build and inside flo-api
	$(WEB) build
	rm -rf internal/api/web/build
	cp -r web/build internal/api/web/build

web-e2e: web-build build ## Browser tests in a container without a network
	web/e2e/run.sh $(E2E)

mock: ## The mock API on 127.0.0.1:8480. Then: npm --prefix web run dev
	go run ./tools/mockapi

.PHONY: deb package-test published-test pilot-test demo-test release-test
deb: ## The package, in dist/
	packaging/build-deb.sh dist

package-test: ## Install, update, back up and remove in clean containers, and the pilot as a whole: PT-08, PT-14
	packaging/tests/run.sh
	internal/update/pt14/run.sh

published-test: ## The update from the newest published release to this tree, and one that fails and goes back by itself. 8 minutes, and the Internet
	packaging/tests/published/run.sh

pilot-test: ## The pilot as a whole: a network, an hour of its flows, the command line and the pages in a browser
	packaging/tests/run.sh pilot

demo-test: ## The demo network: every page of it in a browser, in three themes, and each name opens its thing
	packaging/tests/run.sh demo

release-test: ## The release tool
	uv run --no-project --python 3.15 --with pytest pytest -q -p no:cacheprovider --import-mode=importlib tools/release

# Every Markdown file is a page, and README.md is the first one. Left out: the license of the copied exchange format, and CLAUDE.md,
# which only names AGENTS.md. What git ignores is never a page.
SITE ?= _site
.PHONY: docs docs-test
docs: ## The documentation as a site, in _site/. It stops at a broken link. .github/workflows/pages.yml publishes the same
	uv run tools/md2html/md2html.py . $(SITE) --title flo --release "$$(cat VERSION)" --check \
		--repo-url https://github.com/robert-patrick-texas/flo --exclude contract/netops/LICENSE.md --exclude CLAUDE.md

docs-test: ## The tool that makes the site
	uv run --no-project --python 3.15 --with pytest --with-requirements tools/md2html/md2html.py pytest -q -p no:cacheprovider tools/md2html

.PHONY: outdated upgrade
outdated: ## What has a newer release
	@go list -m -u -f '{{if and .Update (not .Indirect)}}{{.Path}} {{.Version}} -> {{.Update.Version}}{{end}}' all
	@go list -modfile=tools/build.mod -m -u -f '{{if .Update}}{{.Path}} {{.Version}} -> {{.Update.Version}}{{end}}' honnef.co/go/tools golang.org/x/vuln github.com/oapi-codegen/oapi-codegen/v2
	@npm --prefix web outdated || true
	@uv tree --quiet --script tools/md2html/md2html.py --outdated --depth 1 | awk '/^[a-z].*latest: / { sub(/\)/, "", $$4); print $$1, $$2, "->", $$4 }'

upgrade: ## Take the newest release of every Go module. For the web pages, edit web/package.json by the list of outdated
	go get -u ./...
	go mod tidy
	GOFLAGS=-mod=mod go get -modfile=tools/build.mod -tool honnef.co/go/tools/cmd/staticcheck@latest golang.org/x/vuln/cmd/govulncheck@latest github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@latest
