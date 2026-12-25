# syntax=docker/dockerfile:1

# --- Frontend: Inertia assets (public/build) ---------------------------------
# Built on the build machine's native platform: the output is plain JS/CSS,
# so there is no need to emulate the target arch for `npm run build`.
FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS frontend
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY vite.config.ts tsconfig.json ./
# Only copy paths Vite and Tailwind actually read (`@source '../js'` in app.css);
# excluding resources/views and resources/resources.go prevents Go template edits
# from busting the frontend Docker layer.
COPY resources/css ./resources/css
COPY resources/js ./resources/js
COPY resources/images ./resources/images
COPY public ./public
# /demo bundles the seeder's product photos (resources/js/demo/catalog.ts).
# Without them its import.meta.glob matches nothing and the build still passes.
COPY database/seeders/demoimages ./database/seeders/demoimages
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
# Pre-compile heavy third-party deps (especially mattn/go-sqlite3's C amalgamation
# and go.laravel.com) into /root/.cache/go-build so the registry build cache reuses
# them across deploys whenever go.mod/go.sum are unchanged.
RUN CC=""; \
    if [ "$TARGETARCH" != "$BUILDARCH" ] && [ "$TARGETARCH" = "amd64" ]; then CC=x86_64-linux-gnu-gcc; \
    elif [ "$TARGETARCH" != "$BUILDARCH" ] && [ "$TARGETARCH" = "arm64" ]; then CC=aarch64-linux-gnu-gcc; fi; \
    CGO_ENABLED=1 CC="$CC" GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath \
        github.com/mattn/go-sqlite3 \
        github.com/gen2brain/webp \
        github.com/xuri/excelize/v2 \
        go.laravel.com \
        go.laravel.com/web \
        go.laravel.com/console \
        go.laravel.com/db \
        go.laravel.com/inertia \
        go.laravel.com/mail/resend
# Go embeds only resources/views, so a frontend-only merge reuses the binary.
COPY --exclude=resources/js --exclude=resources/css --exclude=public \
    --exclude=package.json --exclude=package-lock.json --exclude=elyx.json \
    --exclude=tsconfig.json --exclude=vite.config.ts . .
# This layer changes on every Go commit: drop the compiler's cache so it is not uploaded.
RUN CC=""; \
    if [ "$TARGETARCH" != "$BUILDARCH" ] && [ "$TARGETARCH" = "amd64" ]; then CC=x86_64-linux-gnu-gcc; \
    elif [ "$TARGETARCH" != "$BUILDARCH" ] && [ "$TARGETARCH" = "arm64" ]; then CC=aarch64-linux-gnu-gcc; fi; \
    CGO_ENABLED=1 CC="$CC" GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/app . && \
    rm -rf /root/.cache/go-build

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
COPY public ./public
COPY --from=frontend /app/public/build ./public/build
COPY entrypoint.sh ./entrypoint.sh
RUN chmod +x ./entrypoint.sh \
    && mkdir -p storage/app/private storage/app/public storage/framework/sessions storage/logs
EXPOSE 8000
ENTRYPOINT ["./entrypoint.sh"]
CMD ["./app"]
