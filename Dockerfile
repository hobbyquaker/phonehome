# syntax=docker/dockerfile:1
#
# The server of phonehome as a container: one static binary with the page inside, running as a user without rights, the
# data in the volume /data. The feeder is not in it: it belongs on the router (docs/deployment.md).
#
#   docker build -t phonehome --build-arg VERSION=$(git describe --tags --always) .
#
# It listens on the loopback address only and needs a reverse proxy with TLS, so it runs with the network of the host; see
# compose.example.yml. Both build stages run on the machine's own architecture and the binary is cross-compiled, so an image
# for another platform (docker buildx build --platform linux/amd64,linux/arm64) needs no emulation.

# 1. The page.
FROM --platform=$BUILDPLATFORM node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

# 2. The binary: pure Go (the SQLite driver needs no C), so it is static.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY web/embed.go web/embed_placeholder.go web/
COPY --from=web /src/web/build web/build
ARG VERSION=dev
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -tags webembed -ldflags "-s -w -X main.version=${VERSION}" \
        -o /out/phonehome ./cmd/phonehome \
    && mkdir /out/data

# 3. The image: no shell, no package manager; CA certificates and time zones come with the base.
FROM gcr.io/distroless/static-debian12:nonroot
LABEL org.opencontainers.image.title="phonehome" \
      org.opencontainers.image.description="Shows which device at home sends how much to whom" \
      org.opencontainers.image.url="https://github.com/hobbyquaker/phonehome" \
      org.opencontainers.image.source="https://github.com/hobbyquaker/phonehome" \
      org.opencontainers.image.documentation="https://github.com/hobbyquaker/phonehome/blob/main/docs/deployment.md" \
      org.opencontainers.image.licenses="AGPL-3.0-only"
COPY LICENSE NOTICE.md internal/licenses/THIRD-PARTY-LICENSES.txt /usr/share/licenses/phonehome/
COPY --from=build /out/phonehome /usr/local/bin/phonehome
# The data directory belongs to the unprivileged user (65532), also as a fresh named volume.
COPY --from=build --chown=65532:65532 /out/data /data
ENV PH_DATA_DIR=/data \
    PH_OPERATORS_FILE=/data/operators.tsv.gz
VOLUME /data
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/phonehome"]
