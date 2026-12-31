# syntax=docker/dockerfile:1
# Build/target architecture is selected by Docker Buildx (--platform linux/amd64).
FROM --platform=$BUILDPLATFORM golang:1.24-bookworm AS build
WORKDIR /src
ARG TARGETOS=linux
ARG TARGETARCH=amd64
# No network downloads are needed for application dependencies.
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/olr ./cmd/olr

FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates busybox \
    && rm -rf /var/lib/apt/lists/* \
    && install -d -m 0700 -o 65532 -g 65532 /var/lib/olr \
    && install -d -m 0755 /etc/olr /usr/share/doc/olr
COPY --from=build /out/olr /usr/local/bin/olr
COPY config.docker.example.json /etc/olr/config.json
COPY LICENSE /usr/share/doc/olr/LICENSE
COPY third_party /usr/share/doc/olr/third_party
EXPOSE 8080
VOLUME ["/var/lib/olr"]
USER 65532:65532
HEALTHCHECK --interval=30s --timeout=3s --start-period=15s --retries=3 CMD ["/bin/busybox", "wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8080/healthz"]
ENTRYPOINT ["/usr/local/bin/olr"]
CMD ["-config", "/etc/olr/config.json"]
