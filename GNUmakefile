default: fmt lint install generate

build:
	go build -v ./...

install: build
	go install -v ./...

lint:
	golangci-lint run

generate:
	cd tools; go generate ./...

docs-validate:
	cd tools; go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs validate --provider-dir .. --provider-name centaur

fmt:
	gofmt -s -w -e .

test:
	go test -v -cover -timeout=120s -parallel=10 ./...

# Starts a Centaur stack in Docker, or uses CENTAUR_ENDPOINT and CENTAUR_API_KEY (an active admin's key) when set.
testacc:
	TF_ACC=1 go test -v -cover -timeout 120m ./...

update-centaur:
	@test -n "$(VERSION)" || { echo "usage: make update-centaur VERSION=vYYYY.MM.N"; exit 1; }
	sed -i.bak 's/^const CentaurVersion = ".*"/const CentaurVersion = "$(VERSION)"/' internal/acctest/stack.go && rm internal/acctest/stack.go.bak
	sed -i.bak -E '/Tested against Centaur/s/v[0-9]+\.[0-9]+\.[0-9]+/$(VERSION)/g' README.md && rm README.md.bak
	curl -fsSL https://raw.githubusercontent.com/paradigmxyz/centaur/$(VERSION)/contrib/chart/charts/agent-sandbox/crds/agents.x-k8s.io_sandboxes.yaml -o internal/acctest/testdata/sandbox-crd.yaml

.PHONY: fmt lint test testacc build install generate docs-validate update-centaur
