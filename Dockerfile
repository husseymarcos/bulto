# syntax=docker/dockerfile:1

# --- Frontend: Inertia assets (public/build) ---------------------------------
# Built on the build machine's native platform: the output is plain JS/CSS,
# so there is no need to emulate the target arch for `npm run build`.
FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS frontend
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
RUN npm run build

# --- Backend: single Go binary -----------------------------------------------
# Cross-compiled natively (GOARCH=$TARGETARCH) instead of emulated, which
# keeps amd64 deploys from an arm64 laptop fast. CGO stays on so the binary
# is dynamically linked against libc, letting gen2brain/webp dlopen native
# libwebp via purego instead of falling back to wasm2go.
FROM --platform=$BUILDPLATFORM golang:1.27-bookworm AS build
ARG TARGETOS=linux
ARG TARGETARCH
ARG BUILDARCH
RUN if [ "$TARGETARCH" != "$BUILDARCH" ] && [ "$TARGETARCH" = "amd64" ]; then \
        apt-get update && apt-get install -y --no-install-recommends gcc-x86-64-linux-gnu libc6-dev-amd64-cross && rm -rf /var/lib/apt/lists/*; \
    elif [ "$TARGETARCH" != "$BUILDARCH" ] && [ "$TARGETARCH" = "arm64" ]; then \
        apt-get update && apt-get install -y --no-install-recommends gcc-aarch64-linux-gnu libc6-dev-arm64-cross && rm -rf /var/lib/apt/lists/*; \
    fi
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend /app/public/build ./public/build
RUN CC=""; \
    if [ "$TARGETARCH" != "$BUILDARCH" ] && [ "$TARGETARCH" = "amd64" ]; then CC=x86_64-linux-gnu-gcc; \
    elif [ "$TARGETARCH" != "$BUILDARCH" ] && [ "$TARGETARCH" = "arm64" ]; then CC=aarch64-linux-gnu-gcc; fi; \
    CGO_ENABLED=1 CC="$CC" GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/app .

# --- Runtime -------------------------------------------------------------------
# The binary embeds the Go views, but Laravel for Go still reads public/
# (built assets + static files) and writes to storage/ next to it.
# libwebp7 + libwebpdemux2 (plus unversioned .so symlinks) let gen2brain/webp
# use native libwebp at runtime instead of the pure-Go wasm2go fallback.
FROM debian:bookworm-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates tzdata libwebp7 libwebpdemux2 \
    && rm -rf /var/lib/apt/lists/* \
    && for lib in libwebp.so.7 libwebpdemux.so.2; do \
        path="$(find /usr/lib -name "$lib" -print -quit)"; \
        test -n "$path" && ln -sf "$path" "${path%.*}"; \
    done \
    && ldconfig
WORKDIR /app
COPY --from=build /out/app ./app
COPY --from=build /src/public ./public
COPY entrypoint.sh ./entrypoint.sh
RUN chmod +x ./entrypoint.sh \
    && mkdir -p storage/app/private storage/app/public storage/framework/sessions storage/logs
EXPOSE 8000
ENTRYPOINT ["./entrypoint.sh"]
CMD ["./app"]
