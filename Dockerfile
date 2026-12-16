# Multi-stage multi-arch image for HaoMesh (Web UI + API + Worker/Gateway + Mihomo).

ARG NODE_IMAGE=node:26-alpine
ARG GO_IMAGE=golang:1.27-alpine
ARG MIHOMO_IMAGE=metacubex/mihomo:v1.19.34
ARG ALPINE_IMAGE=alpine:3.22

FROM --platform=$BUILDPLATFORM ${NODE_IMAGE} AS web-build
ARG NPM_REGISTRY=https://registry.npmjs.org
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --registry="${NPM_REGISTRY}"
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS go-build
ARG TARGETARCH
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/haomesh-api ./cmd/api \
    && CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/haomesh-worker ./cmd/worker \
    && CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/haomesh-migrate ./cmd/migrate \
    && CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/haomesh-probe-sandbox ./cmd/probe-sandbox

FROM ${MIHOMO_IMAGE} AS mihomo

FROM ${ALPINE_IMAGE}
RUN apk add --no-cache ca-certificates tzdata wget \
    && addgroup -g 1000 -S haomesh \
    && adduser -u 1000 -S -G haomesh -h /app haomesh \
    && mkdir -p /app/migrations /app/web/dist /data/gateway /data/geodata \
    && chown -R 1000:1000 /app /data

COPY --from=mihomo /mihomo /usr/local/bin/mihomo
COPY --from=go-build /out/haomesh-api /usr/local/bin/haomesh-api
COPY --from=go-build /out/haomesh-worker /usr/local/bin/haomesh-worker
COPY --from=go-build /out/haomesh-migrate /usr/local/bin/haomesh-migrate
COPY --from=go-build /out/haomesh-probe-sandbox /usr/local/bin/haomesh-probe-sandbox
COPY --from=go-build /src/migrations /app/migrations
COPY --from=web-build /src/web/dist /app/web/dist
COPY deploy/entrypoint.sh /usr/local/bin/entrypoint.sh
RUN chmod +x /usr/local/bin/entrypoint.sh

ENV HOME=/tmp \
    APP_ENV=production \
    HTTP_ADDR=:8080 \
    WEB_DIR=/app/web/dist \
    PROBE_ENABLED=true \
    PROBE_L1_ENABLED=true \
    PROBE_L2_ENABLED=true \
    PROBE_MIHOMO_BIN=/usr/local/bin/mihomo \
    GATEWAY_ENABLED=true \
    GATEWAY_MIHOMO_BIN=/usr/local/bin/mihomo \
    GATEWAY_WORK_DIR=/data/gateway \
    GATEWAY_GEODATA_DIR=/data/geodata

USER 1000:1000
WORKDIR /app
EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
