VERSION ?= 1.0
BUILD_DIR ?= build
PAX := $(BUILD_DIR)/pax

.PHONY: all build test vet check docs install clean docker-build

all: build

build:
	mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o $(PAX) ./cmd/pax

test:
	go test ./...

vet:
	go vet ./...

check: vet test

docs:
	mkdir -p docs
	{ \
	  printf '%s\n' '# Command-line reference' '' \
	    'Generated from the Go CLI. Run `make docs` after changing CLI options.' '' \
	    '```text'; \
	  go run ./cmd/pax --help; \
	  printf '%s\n' '```'; \
	} > docs/CLI.md

install:
	go install -trimpath -ldflags="-s -w -X main.version=$(VERSION)" ./cmd/pax

docker-build:
	docker build --build-arg VERSION=$(VERSION) -t pax:$(VERSION) .

docker-run:
	docker run --rm -it --user "$(shell id -u):$(shell id -g)" -v "$(PWD):/work" pax:$(VERSION) --help

clean:
	rm -f $(PAX)
