# QBE-Go test and build command surface. Run `make help` for the suite matrix.
#
# Targets stop with exit 2 and a message when a required tool, variable, or host
# is missing. They never skip silently. Override variables on the command line
# or in the environment; CI passes CPROC, CPROC_SOURCE, HAREC, QBE_TARGET, etc.

.DEFAULT_GOAL := help

GO ?= go
GOFMT ?= gofmt
NODE ?= node

# C QBE reference binary used by the performance and size budgets.
QBE_C ?= qbe
# QBE-Go CLI produced by build-qbe-go and consumed by test-harec-full.
QBE_GO ?= $(or $(TMPDIR),/tmp)/qbe-go

# Benchmark package. Only this variable names the path; docs and CI use targets.
BENCH_PKG ?= ./test/bench

RUNTIME_TIMEOUT ?= 400s
RV64_SMOKE_TIMEOUT ?= 120s
BUDGET_ITERS ?= 9
BENCH_COUNT ?= 3
FUZZ_SMOKE_TIME ?= 10s
FUZZ_CAMPAIGN_TIME ?= 5m
FUZZ_TIME ?= $(FUZZ_SMOKE_TIME)
COVER_PROFILE ?= coverage.out

# External suites: set the binary/source directly, or derive from a checkout.
CPROC_SRC ?=
CPROC ?= $(if $(CPROC_SRC),$(CPROC_SRC)/cproc)
CPROC_SOURCE ?= $(CPROC_SRC)
HAREC_SRC ?=
HAREC ?= $(if $(HAREC_SRC),$(HAREC_SRC)/.bin/harec)
HAREC_ARCH ?= $(if $(filter aarch64 arm64,$(shell uname -m)),aarch64,x86_64)

RUNTIME_ENV = QBE_RUNTIME=1 $(if $(QBE_TARGET),QBE_TARGET=$(QBE_TARGET))

# Preflight helpers. Arguments must not contain commas or parentheses.
define need_var
	@test -n '$($(1))' || { echo "error: $(1) is not set: $(2)" >&2; exit 2; }
endef
define need_tool
	@command -v '$(1)' >/dev/null 2>&1 || { echo "error: '$(1)' is not an executable on PATH: $(2)" >&2; exit 2; }
endef
define need_linux
	@test "$$(uname -s)" = Linux || { echo "error: $(1) needs a Linux host; this host is $$(uname -s)" >&2; exit 2; }
endef
define need_arm64
	@test "$$($(GO) env GOARCH)" = arm64 || { echo "error: $(1) needs GOARCH=arm64; its packages are arm64-only" >&2; exit 2; }
endef

# Local GitHub Actions runner (optional dev tool; never installed automatically).
# ci-local runs the Linux jobs of .github/workflows/ci.yml through act in Docker.
# act is not GitHub: runner images, secrets, and tool caches differ.
ACT ?= act
ACT_FLAGS ?=
CI_LOCAL_JOBS ?= linux-riscv64 linux-arm64 fuzz-smoke coverage linux-build

.PHONY: help test vet fmt fmt-check build-qbe-go ci-local ci-local-preflight test-macos \
	test-runtime test-runtime-corpus test-generated test-frontends \
	test-cproc test-harec test-harec-full test-rv64-smoke \
	bench-smoke bench perf-budget size-budget \
	fuzz-parse fuzz-pipeline fuzz-smoke fuzz-campaign \
	web-build web-smoke test-web \
	coverage coverage-profile coverage-summary \
	preflight-all test-all

help:
	@printf '%s\n' \
	"QBE-Go test suites (make <target>; variables in parentheses)" \
	"" \
	"Default (host)" \
	"  test                 go test ./... compile+assemble; platform tests run binaries" \
	"  vet / fmt-check / fmt  go vet; gofmt check; fmt rewrites files" \
	"  bench-smoke          benchmarks once (BENCH_PKG)" \
	"  bench                benchmarks with -benchmem (BENCH_COUNT)" \
	"  coverage             coverage-profile + coverage-summary (COVER_PROFILE)" \
	"" \
	"Runtime (executes generated binaries; sets QBE_RUNTIME=1; QBE_TARGET honored)" \
	"  test-runtime         ./test/... (RUNTIME_TIMEOUT)" \
	"  test-runtime-corpus  ./test only: upstream corpus (Linux amd64 CI job)" \
	"  test-generated       semantic/differential/regalloc/abi; arm64 host only" \
	"  test-frontends       test/frontends compile + runtime; arm64 host only" \
	"" \
	"External toolchains" \
	"  test-cproc           Linux; CPROC and CPROC_SOURCE (or CPROC_SRC)" \
	"  test-harec           Linux; HAREC (or HAREC_SRC)" \
	"  test-harec-full      make -C HAREC_SRC check; needs QBE_GO (run build-qbe-go)" \
	"  build-qbe-go         go build ./cmd/qbe-go -> QBE_GO" \
	"" \
	"Staged RV64 (Linux; riscv64-linux-gnu-gcc + qemu-riscv64)" \
	"  test-rv64-smoke      TestRiscv64Smoke only; not full RV64 support" \
	"" \
	"Fuzz" \
	"  fuzz-parse / fuzz-pipeline   FUZZ_TIME (default FUZZ_SMOKE_TIME)" \
	"  fuzz-smoke           both targets, FUZZ_SMOKE_TIME" \
	"  fuzz-campaign        both targets, FUZZ_CAMPAIGN_TIME" \
	"" \
	"Web playground" \
	"  web-build            regenerate web/ artifacts (gitignored)" \
	"  web-smoke            node web/smoke_test.js; needs web-build first" \
	"  test-web             web-build then web-smoke" \
	"" \
	"Budgets (QBE_C = C QBE reference binary)" \
	"  perf-budget          bench budget -iters BUDGET_ITERS" \
	"  size-budget          bench budget -skip-time (size only)" \
	"" \
	"Native macOS (Darwin/arm64 host only; mirrors the CI macos-arm64 job)" \
	"  test-macos           fmt-check vet test bench-smoke test-runtime perf-budget" \
	"                       Full Apple runtime and host-specific budgets run only here." \
	"" \
	"Local CI (optional; needs act and a running Docker daemon; Linux jobs only)" \
	"  ci-local             act workflow_dispatch for CI_LOCAL_JOBS from ci.yml" \
	"                       Not GitHub: runner images and environment differ." \
	"                       macOS job and Apple runtime are NOT run here." \
	"" \
	"Aggregate" \
	"  test-all             preflight-all, then fmt-check vet test bench-smoke" \
	"                       test-runtime test-cproc test-harec build-qbe-go" \
	"                       test-harec-full test-web. Linux only." \
	"                       Excludes RV64 smoke, fuzz, coverage, and budgets." \
	"" \
	"Variables: GO GOFMT NODE QBE_C QBE_GO BENCH_PKG RUNTIME_TIMEOUT RV64_SMOKE_TIMEOUT" \
	"  BUDGET_ITERS BENCH_COUNT FUZZ_SMOKE_TIME FUZZ_CAMPAIGN_TIME FUZZ_TIME" \
	"  COVER_PROFILE CPROC CPROC_SRC CPROC_SOURCE HAREC HAREC_SRC HAREC_ARCH"

test:
	$(GO) test -count=1 ./...

vet:
	$(GO) vet ./...

fmt:
	$(GOFMT) -w .

fmt-check:
	@test -z "$$($(GOFMT) -l .)"

build-qbe-go:
	$(GO) build -o $(QBE_GO) ./cmd/qbe-go

test-runtime:
	$(call need_tool,cc,C compiler to link runtime programs)
	$(RUNTIME_ENV) $(GO) test -count=1 ./test/... -timeout $(RUNTIME_TIMEOUT)

test-runtime-corpus:
	$(call need_tool,cc,C compiler to link runtime programs)
	$(RUNTIME_ENV) $(GO) test -count=1 ./test -timeout $(RUNTIME_TIMEOUT)

test-generated:
	$(call need_arm64,test-generated)
	$(call need_tool,cc,C compiler to link runtime programs)
	QBE_RUNTIME=1 $(GO) test -count=1 ./test/semantic ./test/differential ./test/regalloc ./test/abi -v

test-frontends:
	$(call need_arm64,test-frontends)
	$(call need_tool,cc,C compiler to link runtime programs)
	$(GO) test -count=1 ./test/frontends/...
	QBE_RUNTIME=1 $(GO) test -count=1 ./test/frontends -run TestFrontendRuntime -v

test-cproc:
	$(call need_linux,test-cproc)
	$(call need_var,CPROC,set CPROC or CPROC_SRC)
	$(call need_tool,$(CPROC),CPROC must name a cproc binary with cproc-qbe beside it)
	$(call need_var,CPROC_SOURCE,set CPROC_SOURCE or CPROC_SRC)
	$(call need_tool,cc,C compiler for cproc output)
	CPROC='$(CPROC)' CPROC_SOURCE='$(CPROC_SOURCE)' $(GO) test -count=1 ./test/cproc -v

test-harec:
	$(call need_linux,test-harec)
	$(call need_var,HAREC,set HAREC or HAREC_SRC)
	$(call need_tool,$(HAREC),HAREC must name a harec binary)
	$(call need_tool,cc,C compiler for harec output)
	HAREC='$(HAREC)' $(GO) test -count=1 ./test/harec -v

test-harec-full:
	$(call need_var,HAREC_SRC,harec source checkout with a Makefile)
	$(call need_tool,$(QBE_GO),run make build-qbe-go first or set QBE_GO)
	$(if $(HAREC_SRC),$(MAKE) --no-print-directory -C '$(HAREC_SRC)' check QBE='$(QBE_GO)' ARCH='$(HAREC_ARCH)')

test-rv64-smoke:
	$(call need_linux,test-rv64-smoke)
	$(call need_tool,riscv64-linux-gnu-gcc,cross C compiler for the RV64 smoke)
	$(call need_tool,qemu-riscv64,user-mode emulator for the RV64 smoke)
	QBE_TARGET=riscv64_linux $(GO) test -count=1 ./... -run '^TestRiscv64Smoke$$' -v -timeout $(RV64_SMOKE_TIMEOUT)

bench-smoke:
	$(GO) test $(BENCH_PKG) -run '^$$' -bench . -benchtime=1x

bench:
	$(GO) test $(BENCH_PKG) -bench . -benchmem -count=$(BENCH_COUNT)

perf-budget:
	$(call need_tool,$(QBE_C),set QBE_C to the C QBE binary)
	$(call need_tool,cc,C compiler used by the budget workloads)
	$(GO) run ./cmd/qbe-dev bench budget -qbe '$(QBE_C)' -iters $(BUDGET_ITERS)

size-budget:
	$(call need_tool,$(QBE_C),set QBE_C to the C QBE binary)
	$(call need_tool,cc,C compiler used by the budget workloads)
	$(GO) run ./cmd/qbe-dev bench budget -qbe '$(QBE_C)' -skip-time

fuzz-parse:
	$(GO) test ./parser -run '^$$' -fuzz '^FuzzParse$$' -fuzztime=$(FUZZ_TIME)

fuzz-pipeline:
	$(GO) test ./pipeline -run '^$$' -fuzz '^FuzzCompileSSA$$' -fuzztime=$(FUZZ_TIME)

fuzz-smoke:
	$(MAKE) --no-print-directory fuzz-parse FUZZ_TIME=$(FUZZ_SMOKE_TIME)
	$(MAKE) --no-print-directory fuzz-pipeline FUZZ_TIME=$(FUZZ_SMOKE_TIME)

fuzz-campaign:
	$(MAKE) --no-print-directory fuzz-parse FUZZ_TIME=$(FUZZ_CAMPAIGN_TIME)
	$(MAKE) --no-print-directory fuzz-pipeline FUZZ_TIME=$(FUZZ_CAMPAIGN_TIME)

web-build:
	$(GO) run ./cmd/qbe-dev playground -out web

web-smoke:
	$(call need_tool,$(NODE),node runs web/smoke_test.js)
	$(NODE) web/smoke_test.js

test-web:
	$(call need_tool,$(NODE),node runs web/smoke_test.js)
	$(MAKE) --no-print-directory web-build
	$(MAKE) --no-print-directory web-smoke

coverage: coverage-profile coverage-summary

coverage-profile:
	$(GO) test -count=1 -covermode=atomic -coverprofile=$(COVER_PROFILE) ./...

coverage-summary:
	$(GO) tool cover -func=$(COVER_PROFILE)

ci-local-preflight:
	@command -v '$(ACT)' >/dev/null 2>&1 || { echo "error: act not found on PATH. Install it yourself (for example brew install act; see https://github.com/nektos/act). This Makefile never installs it." >&2; exit 2; }
	@docker info >/dev/null 2>&1 || { echo "error: Docker daemon not reachable. act needs a running Docker engine (Docker Desktop, Colima, or OrbStack)." >&2; exit 2; }

# Runs each listed Linux job of the real workflow file, one act invocation per job,
# in order. Stops at the first failing job. Override CI_LOCAL_JOBS to run a subset.
ci-local: ci-local-preflight
	@set -e; for job in $(CI_LOCAL_JOBS); do echo "==> act job: $$job"; '$(ACT)' workflow_dispatch -W .github/workflows/ci.yml -j "$$job" $(ACT_FLAGS); done

test-macos:
	@test "$$(uname -s)/$$($(GO) env GOARCH)" = Darwin/arm64 || { echo "error: test-macos needs a Darwin/arm64 host; this host is $$(uname -s)/$$($(GO) env GOARCH)" >&2; exit 2; }
	$(call need_tool,cc,C compiler to link runtime programs)
	$(call need_tool,$(QBE_C),set QBE_C to the C QBE binary built as in the CI macOS job)
	$(MAKE) --no-print-directory fmt-check
	$(MAKE) --no-print-directory vet
	$(MAKE) --no-print-directory test
	$(MAKE) --no-print-directory bench-smoke
	$(MAKE) --no-print-directory test-runtime
	$(MAKE) --no-print-directory perf-budget

preflight-all:
	$(call need_linux,test-all)
	$(call need_tool,cc,C compiler for runtime and external suites)
	$(call need_var,CPROC,set CPROC or CPROC_SRC)
	$(call need_tool,$(CPROC),CPROC must name a cproc binary)
	$(call need_var,CPROC_SOURCE,set CPROC_SOURCE or CPROC_SRC)
	$(call need_var,HAREC,set HAREC or HAREC_SRC)
	$(call need_tool,$(HAREC),HAREC must name a harec binary)
	$(call need_var,HAREC_SRC,harec source checkout with a Makefile)
	$(call need_tool,$(NODE),node runs web/smoke_test.js)

# Sequential by design: each step is a separate make invocation, so order holds under -j.
test-all:
	$(MAKE) --no-print-directory preflight-all
	$(MAKE) --no-print-directory fmt-check
	$(MAKE) --no-print-directory vet
	$(MAKE) --no-print-directory test
	$(MAKE) --no-print-directory bench-smoke
	$(MAKE) --no-print-directory test-runtime
	$(MAKE) --no-print-directory test-cproc
	$(MAKE) --no-print-directory test-harec
	$(MAKE) --no-print-directory build-qbe-go
	$(MAKE) --no-print-directory test-harec-full
	$(MAKE) --no-print-directory test-web
