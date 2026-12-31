# syntax=docker/dockerfile:1.7

FROM --platform=$BUILDPLATFORM node:26-alpine AS frontend-build

WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm \
	npm ci --prefer-offline --no-audit --no-fund

COPY frontend/ ./
RUN npm run build && cp -R dist/. /out/

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS go-deps

WORKDIR /src/api
COPY api/go.mod api/go.sum ./
RUN go mod download

FROM go-deps AS api-build

ARG TARGETOS
ARG TARGETARCH

COPY api/ ./
COPY --from=frontend-build /out /src/api/internal/webui/dist
RUN --mount=type=cache,target=/root/.cache/go-build \
	GOOS=$TARGETOS GOARCH=$TARGETARCH CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /shopmon .

FROM --platform=$TARGETPLATFORM gcr.io/distroless/static-debian13:nonroot AS prebuilt

ARG TARGETOS
ARG TARGETARCH

COPY shopmon-${TARGETOS}-${TARGETARCH} /usr/local/bin/shopmon

EXPOSE 8080
ENTRYPOINT ["shopmon"]
CMD ["server"]

FROM --platform=$TARGETPLATFORM gcr.io/distroless/static-debian13:nonroot

COPY --from=api-build /shopmon /usr/local/bin/shopmon

EXPOSE 8080
ENTRYPOINT ["shopmon"]
CMD ["server"]
