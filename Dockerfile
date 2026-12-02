# Usage: docker run --rm -it --user "$(id -u):$(id -g)" -v "$PWD":/repo ghcr.io/zeylos/g9t
FROM --platform=$BUILDPLATFORM golang:1.27-alpine3.24 AS build
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath \
    -ldflags "-s -w -X github.com/zeylos/g9t/cmd.version=${VERSION}" \
    -o /out/g9t .

FROM alpine:3.24
ARG VERSION=dev
ARG REVISION=unknown
LABEL org.opencontainers.image.title="g9t" \
      org.opencontainers.image.description="A terminal user interface for git" \
      org.opencontainers.image.source="https://github.com/zeylos/g9t" \
      org.opencontainers.image.url="https://github.com/zeylos/g9t" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.version="${VERSION#v}" \
      org.opencontainers.image.revision="${REVISION}"
RUN apk add --no-cache git \
    && git config --system --add safe.directory '*'
COPY --from=build /out/g9t /usr/local/bin/g9t
COPY LICENSE THIRD_PARTY_LICENSES.md /usr/share/licenses/g9t/
ENV HOME=/tmp
WORKDIR /repo
ENTRYPOINT ["g9t"]
