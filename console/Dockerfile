FROM node:22.23.4-alpine AS build
# Build identity (ADR 0028). Unset args produce a debug build of the VERSION file's base version.
ARG ORBIT_BUILD_CHANNEL=debug
ARG ORBIT_BASE_VERSION=
ARG ORBIT_BUILD_COMMIT=
WORKDIR /src
COPY package.json package-lock.json VERSION ./
COPY console/package.json console/package.json
RUN npm ci
COPY scripts/build-info.mjs scripts/build-info.d.mts scripts/
COPY console/ console/
RUN ORBIT_BUILD_CHANNEL="$ORBIT_BUILD_CHANNEL" ORBIT_BASE_VERSION="$ORBIT_BASE_VERSION" \
    ORBIT_BUILD_COMMIT="$ORBIT_BUILD_COMMIT" npm run build
FROM caddy:2.10.2-alpine
COPY --from=build /src/console/dist /srv
COPY infrastructure/Console.Caddyfile /etc/caddy/Caddyfile
