FROM golang:1.27.4-alpine AS build
# Build identity (ADR 0028). Unset args produce a debug build of the VERSION file's base version.
ARG ORBIT_BUILD_CHANNEL=debug
ARG ORBIT_BASE_VERSION=
ARG ORBIT_BUILD_COMMIT=
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY VERSION /VERSION
COPY backend/ ./
RUN base="${ORBIT_BASE_VERSION:-$(tr -d '[:space:]' < /VERSION)}" && \
    pkg=example.com/orbit/backend/internal/buildinfo && \
    ldflags="-X ${pkg}.Channel=${ORBIT_BUILD_CHANNEL} -X ${pkg}.BaseVersion=${base} -X ${pkg}.Commit=${ORBIT_BUILD_COMMIT}" && \
    CGO_ENABLED=0 go build -trimpath -ldflags "$ldflags" -o /out/server ./cmd/server && \
    CGO_ENABLED=0 go build -trimpath -o /out/migrate ./cmd/migrate && \
    CGO_ENABLED=0 go build -trimpath -o /out/orbitctl ./cmd/orbitctl
FROM alpine:3.22.2
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 orbit
COPY --from=build /out/ /usr/local/bin/
USER orbit
EXPOSE 8080
ENTRYPOINT ["server"]
