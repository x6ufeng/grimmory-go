# syntax=docker/dockerfile:1
FROM golang:1.23-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/grimmory ./cmd/grimmory

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates wget \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=build /out/grimmory /usr/local/bin/grimmory
# Optional: copy a pre-built Angular frontend into web/dist at image-build time.
COPY web /app/web
ENV APP_PATH_CONFIG=/app/data \
    APP_BOOKDROP_FOLDER=/bookdrop \
    WEB_DIR=/app/web/dist \
    TZ=UTC
EXPOSE 6060
VOLUME ["/app/data", "/books", "/bookdrop"]
HEALTHCHECK --interval=60s --timeout=10s --start-period=15s --retries=5 \
  CMD wget -q --spider http://127.0.0.1:6060/api/v1/healthcheck || exit 1
USER 1000:1000
ENTRYPOINT ["/usr/local/bin/grimmory"]
