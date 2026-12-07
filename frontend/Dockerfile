# Stage 1: Build static React + TypeScript bundle with Bun
FROM oven/bun:1-alpine AS builder

WORKDIR /app

COPY package.json bun.lock ./
RUN bun install --frozen-lockfile

COPY . .

ARG GIT_BRANCH=local
ARG GIT_SHA=unknown
ENV GIT_BRANCH=${GIT_BRANCH} \
    GIT_SHA=${GIT_SHA}

RUN bun run build

# Stage 2: Serve static SPA (/var/www/dist) + reverse-proxy /api/* via umputun/reproxy
FROM umputun/reproxy:latest

COPY --from=builder /app/dist /var/www/dist

# `\$1` keeps Docker from expanding the regex capture at build time.
ENV LISTEN=0.0.0.0:8080 \
    STATIC_ENABLED=true \
    STATIC_RULES="*,^/api/(.*),http://backend:8080/api/\$1,http://backend:8080/ping;*,^/self-service/(.*),http://kratos:4433/self-service/\$1;*,^/sessions/(.*),http://kratos:4433/sessions/\$1" \
    ASSETS_LOCATION=/var/www/dist \
    ASSETS_SPA=true \
    GZIP=true

EXPOSE 8080
