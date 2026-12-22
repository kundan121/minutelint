# All targets run inside Docker. Nothing is installed on the host.
IMAGE  ?= minutelint-dev
DOCKER ?= docker
RUN     = $(DOCKER) run --rm -v "$(CURDIR)":/src -w /src \
          -v minutelint-gomod:/go/pkg/mod -v minutelint-gocache:/root/.cache \
          $(IMAGE)

.PHONY: image test lint build wasm parity licenses snapshot demo

image:
	$(DOCKER) build -f Dockerfile.dev -t $(IMAGE) .

test: image
	$(RUN) go test -race ./...

lint: image
	$(RUN) sh -c 'go vet ./... && golangci-lint run'

build: image
	$(RUN) go build -trimpath -o bin/minutelint ./cmd/minutelint

# The browser build, plus the two things parity needs next to it.
wasm: image
	$(RUN) sh -c 'CGO_ENABLED=0 go build -trimpath -o bin/minutelint ./cmd/minutelint && sh scripts/build-wasm.sh bin'

# Browser results must match the command-line tool on every test file.
NODE ?= node:22-alpine
parity: wasm
	$(DOCKER) run --rm -v "$(CURDIR)":/src -w /src $(NODE) \
	  node site/test/parity.mjs bin/minutelint bin/minutelint.wasm bin/wasm_exec.js

# Refresh third_party/licenses from the modules the binary uses.
licenses: image
	$(RUN) sh -c 'GOBIN=/tmp/gobin go install github.com/google/go-licenses@v1.6.0 && \
	  rm -rf third_party/licenses && \
	  /tmp/gobin/go-licenses save ./cmd/minutelint --save_path third_party/licenses --ignore github.com/kundan121/minutelint'

# Re-record docs/demo/demo.gif from testdata/ with vhs.
VHS ?= ghcr.io/charmbracelet/vhs@sha256:7aeb3b71e4bb872e0177b6945a622c252ee9ced46b7a0007ede1b96c557799ca
demo: image
	$(RUN) sh -c 'CGO_ENABLED=0 go build -trimpath -o bin/minutelint ./cmd/minutelint'
	$(DOCKER) run --rm -v "$(CURDIR)":/src -w /src $(VHS) docs/demo/demo.tape

# Build every release archive into dist/ without publishing (no Docker image).
GORELEASER ?= goreleaser/goreleaser:v2.20.6
snapshot:
	$(DOCKER) run --rm -v "$(CURDIR)":/src -w /src -v minutelint-gomod:/go/pkg/mod \
	  $(GORELEASER) release --snapshot --clean --skip=docker,publish
