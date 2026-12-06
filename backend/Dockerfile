# Stage 1: Build Go REST server binary
FROM golang:1.27-alpine AS build

ARG APP_NAME=compliance-calendar
ARG GIT_BRANCH
ARG GIT_SHA

ENV CGO_ENABLED=0

WORKDIR /build

COPY go.mod go.sum ./
RUN go mod download

COPY . .

# The build context is ./backend (no .git), so the revision comes from build
# args supplied by the Makefile / compose; fall back to "local" outside of it.
RUN \
    version="${GIT_BRANCH:-local}-$(echo "${GIT_SHA:-unknown}" | cut -c1-7)-$(date +%Y%m%dT%H:%M:%S)" && \
    echo "app=${APP_NAME} version=${version}" && \
    go build -trimpath -o /build/dist/rest \
        -ldflags "-X main.appName=${APP_NAME} -X main.revision=${version} -s -w" \
        ./cmd/rest

# Stage 2: Minimal non-root runtime image (BusyBox includes wget for healthcheck)
FROM alpine:3.21

RUN adduser -D -H -u 10001 app

WORKDIR /srv

COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /build/dist/rest /srv/rest

USER 10001:10001

ENV HTTP_PORT=8080 \
    AS_OF=2026-10-21 \
    SEED_DIR=/seed

EXPOSE 8080

ENTRYPOINT ["/srv/rest"]
