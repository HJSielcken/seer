# --- frontend
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
# The texts shared with the Android app.
COPY core/strings/ /src/core/strings/
# Which version an error is of, and with a token the source maps go to Sentry.
ARG VERSION=dev
RUN --mount=type=secret,id=sentry_auth_token \
    VITE_VERSION="$VERSION" SENTRY_AUTH_TOKEN="$(cat /run/secrets/sentry_auth_token 2>/dev/null)" npm run build

# --- backend
FROM golang:1.26-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-trimpath
COPY go.mod go.sum ./
RUN go mod download
COPY internal/ ./internal/
# Compiles all but the frontend's part, side by side with the build of the frontend.
RUN go build ./internal/...
COPY cmd/ ./cmd/
COPY web/embed.go ./web/
COPY --from=web /src/web/dist ./web/dist
# What seer calls itself under System.
ARG VERSION=dev
RUN go build -ldflags="-s -w -X github.com/HJSielcken/seer/internal/core.Version=$VERSION" -o /out/seer ./cmd/seer

# --- runtime: static binaries, CA certs and tzdata only
FROM gcr.io/distroless/static-debian12:nonroot
# Checks video files for damage (internal/videocheck). It is most of the image: 64 MB to download.
COPY --from=mwader/static-ffmpeg:9.1-1 /ffmpeg /usr/bin/ffmpeg
COPY --from=build /out/seer /seer
ENV SEER_DATA_DIR=/config SEER_LISTEN=:8484
VOLUME /config
EXPOSE 8484
ENTRYPOINT ["/seer"]
