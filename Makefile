.PHONY: dev build test test-race lint fmt vet run clean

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
