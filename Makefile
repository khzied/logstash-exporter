IMAGE    ?= logstash-exporter
VERSION  ?= dev
REVISION ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
# Logstash release used by "make e2e".
LOGSTASH ?= 9.6.0

DOCKER_ARGS = --build-arg VERSION=$(VERSION) --build-arg REVISION=$(REVISION) -t $(IMAGE):$(VERSION)

# Latest patch of every Logstash 8 and 9 minor release, used by "make compat".
COMPAT = 8.0.1 8.1.3 8.2.3 8.3.3 8.4.3 8.5.3 8.6.2 8.7.1 8.8.2 8.9.2 8.10.4 \
         8.11.4 8.12.2 8.13.4 8.14.3 8.15.5 8.16.6 8.17.10 8.18.8 8.19.26 \
         9.0.8 9.1.10 9.2.8 9.3.8 9.4.10 9.5.8 9.6.0

GRYPE = anchore/grype:v0.124.0@sha256:4a04a5aa499cf7b31034a7a64adc098d642ab35b76535db878503dfacf8e9a77

.PHONY: test docker docker-push dockerhub e2e compat scan-code scan-image

test:
	go vet ./...
	go test -race -cover ./...

docker:
	docker build $(DOCKER_ARGS) .

# Builds for amd64 and arm64, and pushes: set IMAGE to your registry path.
docker-push:
	docker buildx build --platform linux/amd64,linux/arm64 $(DOCKER_ARGS) \
	  --sbom=true --provenance=mode=max --push .

# Copies a released image from ghcr.io to Docker Hub. LATEST= leaves latest alone.
LATEST ?= latest
dockerhub:
	./scripts/dockerhub.sh "$(VERSION)" $(LATEST)

e2e: docker
	./scripts/e2e.sh $(IMAGE):$(VERSION) $(LOGSTASH)

# Downloads about 450 MB per release, and removes each image it downloaded.
compat: docker
	@failed=; for v in $(COMPAT); do \
	  ls=docker.elastic.co/logstash/logstash:$$v; had=$$(docker images -q $$ls); \
	  echo "== $$v"; ./scripts/e2e.sh $(IMAGE):$(VERSION) $$v || failed="$$failed $$v"; \
	  [ -n "$$had" ] || docker rmi $$ls >/dev/null 2>&1 || true; \
	done; \
	if [ -n "$$failed" ]; then echo "FAILED:$$failed"; exit 1; fi; echo "all releases passed"

scan-code:
	go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...

# Fails on high and critical vulnerabilities in the image.
scan-image: docker
	docker run --rm -v /var/run/docker.sock:/var/run/docker.sock $(GRYPE) docker:$(IMAGE):$(VERSION) --fail-on high
