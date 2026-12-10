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
# keeps amd64 deploys from an arm64 laptop fast. modernc.org/sqlite is pure
# Go, so CGO stays off.
FROM --platform=$BUILDPLATFORM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend /app/public/build ./public/build
ARG TARGETOS=linux
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/app .

# --- Runtime -------------------------------------------------------------------
# The binary embeds the Go views, but Laravel for Go still reads public/
# (built assets + static files) and writes to storage/ next to it.
FROM debian:bookworm-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates tzdata \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=build /out/app ./app
COPY --from=build /src/public ./public
COPY entrypoint.sh ./entrypoint.sh
RUN chmod +x ./entrypoint.sh \
    && mkdir -p storage/app/private storage/app/public storage/framework/sessions storage/logs
EXPOSE 8000
ENTRYPOINT ["./entrypoint.sh"]
CMD ["./app"]
