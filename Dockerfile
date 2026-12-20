# syntax=docker/dockerfile:1
# The build stage always runs natively and cross-compiles for the target.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.25 AS build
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
FROM gcr.io/distroless/static-debian13:nonroot
LABEL org.opencontainers.image.licenses=MIT
COPY --from=build /licenses /licenses
COPY --from=build /logstash-exporter /logstash-exporter
EXPOSE 9198
USER 65532:65532
ENTRYPOINT ["/logstash-exporter"]
