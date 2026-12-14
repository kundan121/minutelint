# All targets run inside Docker. Nothing is installed on the host.
IMAGE  ?= minutelint-dev
DOCKER ?= docker
RUN     = $(DOCKER) run --rm -v "$(CURDIR)":/src -w /src \
          -v minutelint-gomod:/go/pkg/mod -v minutelint-gocache:/root/.cache \
          $(IMAGE)

.PHONY: image test lint build

image:
	$(DOCKER) build -f Dockerfile.dev -t $(IMAGE) .

test: image
	$(RUN) go test -race ./...

lint: image
	$(RUN) sh -c 'go vet ./... && golangci-lint run'

build: image
	$(RUN) go build -trimpath -o bin/minutelint ./cmd/minutelint
