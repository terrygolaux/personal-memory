FROM golang:1.27.5-alpine AS build
ARG TARGETOS
ARG TARGETARCH
RUN apk add --no-cache gcc musl-dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
ARG RELEASE_SECURITY=false
RUN if [ "$RELEASE_SECURITY" = true ]; then \
      GOBIN=/usr/local/bin go install golang.org/x/vuln/cmd/govulncheck@v1.10.0; \
    fi
COPY . .
ENV CGO_ENABLED=1 GOMAXPROCS=1
ARG VCS_REF=unknown
ARG VCS_MODIFIED=unknown
ARG BUILD_DATE=unknown
RUN --mount=type=cache,id=personal-memory-go-build,target=/root/.cache/go-build \
    if [ "$RELEASE_SECURITY" = true ]; then \
      govulncheck -tags 'sqlite_fts5,sqlite_omit_load_extension,netgo,osusergo' ./cmd/memory || exit 1; \
    fi && \
    go test -count=1 -p 1 -tags 'sqlite_fts5 sqlite_omit_load_extension netgo osusergo' ./... && \
    go vet -tags 'sqlite_fts5 sqlite_omit_load_extension netgo osusergo' ./... && \
    GOOS=$TARGETOS GOARCH=$TARGETARCH go build -buildvcs=false -p 1 \
      -tags 'sqlite_fts5 sqlite_omit_load_extension netgo osusergo' \
      -trimpath -ldflags="-s -w -linkmode external -extldflags -static -X personal-memory/internal/buildinfo.revision=$VCS_REF -X personal-memory/internal/buildinfo.modified=$VCS_MODIFIED -X personal-memory/internal/buildinfo.builtAt=$BUILD_DATE" -o /out/memory ./cmd/memory && \
    mkdir -p /out/data && chmod 700 /out/data
FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /usr/local/go/lib/time/zoneinfo.zip /zoneinfo.zip
COPY --from=build /out/memory /memory
COPY --from=build --chown=1000:1000 --chmod=0700 /out/data /data
ENV ZONEINFO=/zoneinfo.zip GOMEMLIMIT=64MiB GOMAXPROCS=2 MEMORY_STORE=sqlite MEMORY_DB_PATH=/data/memory.sqlite SQLITE_TMPDIR=/data
USER 1000:1000
EXPOSE 3000
HEALTHCHECK --interval=15s --timeout=3s --start-period=30s --retries=5 CMD ["/memory", "healthcheck"]
ENTRYPOINT ["/memory"]
