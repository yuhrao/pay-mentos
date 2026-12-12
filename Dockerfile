# syntax=docker/dockerfile:1
# Build one service binary: docker build --build-arg SERVICE=<auth|wallet|gateway|transfer|notification> .

ARG GO_VERSION=1.27

FROM golang:${GO_VERSION}-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./

RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .

ARG SERVICE
ARG VERSION

RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -ldflags "-s -w -X main.version=${VERSION}" \
    -o /out/app ./cmd/${SERVICE}

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/app /app

USER nonroot:nonroot

ENTRYPOINT ["/app"]

HEALTHCHECK --interval=10s --timeout=3s --start-period=30s --start-interval=1s \
    CMD ["/app", "-healthcheck"]
