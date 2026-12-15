FROM golang:alpine AS build
WORKDIR /src
COPY go.mod ./
COPY src ./src
RUN CGO_ENABLED=0 go build -trimpath -o /teacup ./src

FROM alpine
RUN adduser -D -H -u 10001 teacup && mkdir -p /app/uploads && chown teacup /app/uploads
WORKDIR /app
COPY --from=build /teacup ./teacup
USER teacup
# .env is mounted at runtime (see docker-compose.yml), never baked into the image.
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -qO- "http://127.0.0.1:${PORT:-8080}/healthz" >/dev/null || exit 1
CMD ["./teacup"]
