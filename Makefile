.PHONY: dev build test test-race lint fmt vet run clean dashboard-install dashboard-test dashboard-build dashboard-lint dashboard-e2e

BINARY := ai-gateway
CMD := ./cmd/ai-gateway

dev:
	go run $(CMD) start --config configs/config.example.yaml

build:
	go build -o bin/$(BINARY) $(CMD)

run: build
	./bin/$(BINARY) start --config configs/config.example.yaml

test:
	go test ./...

test-race:
	go test -race ./...

lint:
	go vet ./...

fmt:
	go fmt ./...

vet:
	go vet ./...

clean:
	rm -rf bin/ dist/ coverage.txt coverage.html

dashboard-install:
	cd apps/dashboard && bun install

dashboard-test:
	cd apps/dashboard && bun test src/utils.test.ts

dashboard-build:
	cd apps/dashboard && bun run build

dashboard-lint:
	cd apps/dashboard && bun run lint

dashboard-e2e:
	bash scripts/dashboard-e2e.sh
