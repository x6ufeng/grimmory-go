# Angular production build is part of the image. A Dockge / compose rebuild
# serves the UI from WEB_DIR (/app/web/dist) with no extra frontend step.
# No BuildKit cache mounts: Dockge and stock docker build must work as-is.
# Frontend and Go stages run on the build host; the final image is the target.
FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS frontend
WORKDIR /frontend
ENV CI=1 \
    NG_CLI_ANALYTICS=false \
    PNPM_HOME=/pnpm \
    PATH="/pnpm:${PATH}"
RUN corepack enable && corepack prepare pnpm@10.34.6 --activate
COPY frontend/package.json frontend/pnpm-lock.yaml ./
RUN pnpm config set store-dir /pnpm/store && \
    pnpm install --frozen-lockfile
COPY frontend/ ./
RUN pnpm run build:prod

FROM --platform=$BUILDPLATFORM golang:1.24-bookworm AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY migrations/ ./migrations/
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -ldflags="-s -w" -o /out/grimmory ./cmd/grimmory

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates tzdata wget \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /app
RUN mkdir -p /app/data /books /bookdrop && chown 1000:1000 /app/data /books /bookdrop
COPY --from=build /out/grimmory /usr/local/bin/grimmory
COPY --from=frontend --chown=1000:1000 /frontend/dist/grimmory/browser /app/web/dist
ENV APP_PATH_CONFIG=/app/data \
    APP_BOOKDROP_FOLDER=/bookdrop \
    WEB_DIR=/app/web/dist \
    TZ=UTC
EXPOSE 6060
VOLUME ["/app/data", "/books", "/bookdrop"]
HEALTHCHECK --interval=30s --timeout=10s --start-period=20s --retries=3 \
  CMD wget -q --no-proxy --spider -T 5 http://127.0.0.1:6060/api/v1/healthcheck || exit 1
USER 1000:1000
ENTRYPOINT ["/usr/local/bin/grimmory"]
