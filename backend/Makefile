.PHONY: run build test race vet fmt tidy clean

BIN := bin/server

run:
	go run ./cmd/server

build:
	go build -o $(BIN) ./cmd/server

test:
	go test ./...

race:
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

tidy:
	go mod tidy

clean:
	rm -rf bin
