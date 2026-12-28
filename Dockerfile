FROM golang:1.27.5-alpine3.25@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS builder

WORKDIR /go/src/github.com/mxssl/wait-for-pg
COPY go.mod go.sum ./
RUN go mod download
COPY . .

# Compile binary
RUN CGO_ENABLED=0 \
	GOOS="$(go env GOHOSTOS)" \
	GOARCH="$(go env GOHOSTARCH)" \
	go build -v -trimpath -ldflags="-s -w" -o wait-for-pg

# Copy compiled binary to minimal distroless image
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

COPY --from=builder --chmod=0555 /go/src/github.com/mxssl/wait-for-pg/wait-for-pg /usr/local/bin/wait-for-pg
USER 65532:65532
