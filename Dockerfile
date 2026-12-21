# syntax=docker/dockerfile:1
# The build stage always runs natively and cross-compiles for the target.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.25@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG TARGETOS TARGETARCH
ARG VERSION=dev
ARG REVISION=unknown
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags "-s -w -X github.com/prometheus/common/version.Version=$VERSION -X github.com/prometheus/common/version.Revision=$REVISION" \
    -o /logstash-exporter .
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH ./scripts/licenses.sh /licenses

# No shell or package manager; includes CA certificates for https targets.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
LABEL org.opencontainers.image.licenses=MIT
COPY --from=build /licenses /licenses
COPY --from=build /logstash-exporter /logstash-exporter
EXPOSE 9198
USER 65532:65532
ENTRYPOINT ["/logstash-exporter"]
