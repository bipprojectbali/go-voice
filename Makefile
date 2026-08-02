# Makefile go-voice — semua perintah dijalankan dari root repo.
# Pola diadaptasi dari tts-go/Makefile.

BINARY  := go-voice
VERSION ?= $(shell cat VERSION 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

ARGS ?=
PKG  ?= ./...
RUN  ?=

.DEFAULT_GOAL := help

## help: tampilkan daftar target
.PHONY: help
help:
	@grep -E '^## ' $(MAKEFILE_LIST) | sed 's/## /  /'

## build: build binary go-voice (dengan strip symbol + versi)
.PHONY: build
build:
	go build -ldflags "$(LDFLAGS)" -o $(BINARY) .

## build-dev: build cepat tanpa strip (untuk iterasi)
.PHONY: build-dev
build-dev:
	go build -o $(BINARY) .

## run: build lalu jalankan — make run ARGS='talk'
.PHONY: run
run: build-dev
	./$(BINARY) $(ARGS)

## test: semua unit test murni (offline, tanpa ONNX runtime/hardware)
.PHONY: test
test:
	go test $(PKG)

## test-integration: test yang butuh model ONNX asli / hardware (env-gated, manual)
.PHONY: test-integration
test-integration:
	GOVOICE_INTEGRATION=1 go test -tags integration $(PKG)

## test-one: satu test — make test-one RUN=TestFoo PKG=./resolve/
.PHONY: test-one
test-one:
	go test -run $(RUN) $(PKG)

## test-v: semua test dengan output verbose
.PHONY: test-v
test-v:
	go test -v $(PKG)

## vet: go vet (static check)
.PHONY: vet
vet:
	go vet ./...

## fmt: format seluruh source
.PHONY: fmt
fmt:
	go fmt ./...

## tidy: rapikan go.mod / go.sum
.PHONY: tidy
tidy:
	go mod tidy

## check: gerbang pra-commit — fmt + vet + test
.PHONY: check
check: fmt vet test

## version: tampilkan versi saat ini
.PHONY: version
version:
	@cat VERSION

## bump-patch: naikkan versi patch (x.y.Z) di file VERSION
.PHONY: bump-patch
bump-patch:
	@$(call do_bump,patch)

## bump-minor: naikkan versi minor (x.Y.0) di file VERSION
.PHONY: bump-minor
bump-minor:
	@$(call do_bump,minor)

## bump-major: naikkan versi major (X.0.0) di file VERSION
.PHONY: bump-major
bump-major:
	@$(call do_bump,major)

define do_bump
	old=$$(cat VERSION); \
	case "$$old" in \
	  [0-9]*.[0-9]*.[0-9]*) ;; \
	  *) echo "VERSION '$$old' bukan format semver x.y.z"; exit 1;; \
	esac; \
	maj=$${old%%.*}; rest=$${old#*.}; min=$${rest%%.*}; pat=$${rest#*.}; \
	case "$(1)" in \
	  major) maj=$$((maj+1)); min=0; pat=0;; \
	  minor) min=$$((min+1)); pat=0;; \
	  patch) pat=$$((pat+1));; \
	esac; \
	new="$$maj.$$min.$$pat"; \
	printf '%s\n' "$$new" > VERSION; \
	echo "$$old -> $$new"
endef

## clean: hapus binary + artefak build
.PHONY: clean
clean:
	rm -f $(BINARY)
	go clean
