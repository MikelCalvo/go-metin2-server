# syntax=docker/dockerfile:1.7

FROM docker.io/library/golang:1.26-bookworm AS build
WORKDIR /src

COPY go.mod ./
RUN go mod download

COPY . .

ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_DATE=unknown
ARG GITHUB_RUN_ID=
ARG GITHUB_RUN_ATTEMPT=
ENV CGO_ENABLED=0
ENV BUILDINFO_PKG=github.com/MikelCalvo/go-metin2-server/internal/buildinfo

RUN GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath=false -buildvcs=true \
    -ldflags="-X ${BUILDINFO_PKG}.Version=${VERSION} -X ${BUILDINFO_PKG}.Commit=${COMMIT} -X ${BUILDINFO_PKG}.BuildDate=${BUILD_DATE} -X ${BUILDINFO_PKG}.WorkflowRunID=${GITHUB_RUN_ID} -X ${BUILDINFO_PKG}.WorkflowRunAttempt=${GITHUB_RUN_ATTEMPT}" \
    -o /out/authd ./cmd/authd && \
    GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath=false -buildvcs=true \
    -ldflags="-X ${BUILDINFO_PKG}.Version=${VERSION} -X ${BUILDINFO_PKG}.Commit=${COMMIT} -X ${BUILDINFO_PKG}.BuildDate=${BUILD_DATE} -X ${BUILDINFO_PKG}.WorkflowRunID=${GITHUB_RUN_ID} -X ${BUILDINFO_PKG}.WorkflowRunAttempt=${GITHUB_RUN_ATTEMPT}" \
    -o /out/gamed ./cmd/gamed && \
    GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath=false -buildvcs=true \
    -ldflags="-X ${BUILDINFO_PKG}.Version=${VERSION} -X ${BUILDINFO_PKG}.Commit=${COMMIT} -X ${BUILDINFO_PKG}.BuildDate=${BUILD_DATE} -X ${BUILDINFO_PKG}.WorkflowRunID=${GITHUB_RUN_ID} -X ${BUILDINFO_PKG}.WorkflowRunAttempt=${GITHUB_RUN_ATTEMPT}" \
    -o /out/metin2-migrate ./cmd/metin2-migrate

FROM gcr.io/distroless/static-debian12:nonroot AS runtime
ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_DATE=unknown
ARG GITHUB_RUN_ID=
ARG GITHUB_RUN_ATTEMPT=
LABEL org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.created="${BUILD_DATE}" \
      com.github.actions.run_id="${GITHUB_RUN_ID}" \
      com.github.actions.run_attempt="${GITHUB_RUN_ATTEMPT}"
WORKDIR /app
COPY --from=build /out/authd /app/authd
COPY --from=build /out/gamed /app/gamed
COPY --from=build /out/metin2-migrate /app/metin2-migrate
ENV METIN2_GAMED_PPROF_ADDR=127.0.0.1:6060 \
    METIN2_AUTHD_PPROF_ADDR=127.0.0.1:6061
USER nonroot:nonroot
ENTRYPOINT ["/app/gamed"]

FROM gcr.io/distroless/static-debian12:debug-nonroot AS runtime-debug
ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_DATE=unknown
ARG GITHUB_RUN_ID=
ARG GITHUB_RUN_ATTEMPT=
LABEL org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.created="${BUILD_DATE}" \
      com.github.actions.run_id="${GITHUB_RUN_ID}" \
      com.github.actions.run_attempt="${GITHUB_RUN_ATTEMPT}"
WORKDIR /app
COPY --from=build /out/authd /app/authd
COPY --from=build /out/gamed /app/gamed
COPY --from=build /out/metin2-migrate /app/metin2-migrate
ENV METIN2_GAMED_PPROF_ADDR=127.0.0.1:6060 \
    METIN2_AUTHD_PPROF_ADDR=127.0.0.1:6061
USER nonroot:nonroot
ENTRYPOINT ["/app/gamed"]
