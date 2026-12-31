# --- frontend
FROM node:26-alpine AS web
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
FROM golang:1.27-alpine AS build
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
# The app ID of seer's own player for Chromecasts. Without it they get Google's.
ARG CAST_APP_ID=
RUN go build -ldflags="-s -w -X github.com/HJSielcken/seer/internal/core.Version=$VERSION -X github.com/HJSielcken/seer/internal/play.CastApp=$CAST_APP_ID" -o /out/seer ./cmd/seer

# --- the ffmpeg of Jellyfin, which has the drivers for the graphics chips of Intel and AMD
FROM scratch AS ffmpeg-amd64
ADD --checksum=sha256:75f75e8f7cdcf74a4b2733b361d63934b36366f1a2e225dd8bca4003e8e84c4f https://github.com/jellyfin/jellyfin-ffmpeg/releases/download/v8.1.4-1/jellyfin-ffmpeg8_8.1.4-1-noble_amd64.deb /ffmpeg.deb
FROM scratch AS ffmpeg-arm64
ADD --checksum=sha256:d50362ff83c240907890949e862a198a962f9d23cb92e86e1868d92ad6a266c1 https://github.com/jellyfin/jellyfin-ffmpeg/releases/download/v8.1.4-1/jellyfin-ffmpeg8_8.1.4-1-noble_arm64.deb /ffmpeg.deb
FROM ffmpeg-$TARGETARCH AS ffmpeg

# --- runtime: ffmpeg with what it needs, CA certs and tzdata
FROM ubuntu:24.04
# Converts streams (internal/convert) and checks video files for damage (internal/videocheck).
# It is nearly all of the image: 130 MB to download.
RUN --mount=from=ffmpeg,target=/deb \
    apt-get update && apt-get install -y --no-install-recommends ca-certificates tzdata /deb/ffmpeg.deb \
    && ln -s /usr/lib/jellyfin-ffmpeg/ffmpeg /usr/bin/ffmpeg \
    && rm -rf /var/lib/apt/lists/* /var/cache/apt /var/log/apt /var/log/dpkg.log
COPY --from=build /out/seer /seer
ENV SEER_DATA_DIR=/config SEER_LISTEN=:8484
VOLUME /config
EXPOSE 8484
# As before, when it was built on distroless. The compose file has its own.
USER 65532:65532
ENTRYPOINT ["/seer"]
