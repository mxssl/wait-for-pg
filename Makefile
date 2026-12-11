BINARY_NAME=wait-for-pg
CURRENT_DIR=$(shell pwd)
TAG=$(shell git describe --tags --exact-match)
DOCKER_REGISTRY=mxssl

.PHONY: all build clean lint test github-release-dry github-release docker-release

all: build

build:
	go build -v -o ${BINARY_NAME}

clean:
	rm -f ${BINARY_NAME}

lint:
	golangci-lint run -v

test:
	go test -v ./...

tidy:
	go mod tidy

deps-update:
	go get -u ./...

github-release-dry:
	@echo "TAG: ${TAG}"
	goreleaser release --clean --snapshot --skip=publish

github-release:
	@echo "TAG: ${TAG}"
	goreleaser release --clean

docker-release:
	@echo "Registry: ${DOCKER_REGISTRY}"
	@echo "TAG: ${TAG}"
	docker build --tag ${DOCKER_REGISTRY}/${BINARY_NAME}:${TAG} .
	docker push ${DOCKER_REGISTRY}/${BINARY_NAME}:${TAG}
