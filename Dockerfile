# syntax=docker/dockerfile:1
# Build one service binary: docker build --build-arg SERVICE=<auth|wallet|gateway|transfer|notification> .

ARG GO_VERSION=1.27

FROM golang:${GO_VERSION}-alpine AS build
ARG SERVICE
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -ldflags "-s -w" -o /out/app ./cmd/${SERVICE}

FROM scratch
COPY --from=build /out/app /app
ENTRYPOINT ["/app"]
