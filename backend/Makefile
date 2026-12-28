.PHONY: run build all web test race vet fmt tidy clean openapi

BIN := bin/server

run:
	go run ./cmd/server

build:
	go build -o $(BIN) ./cmd/server

# 一条命令搞定：前端构建 → 产物拷入 → 编译并嵌入二进制。
all: web build

# 构建前端并嵌入二进制（需要 node/npm）。
web:
	cd ../web && npm run build
	rm -rf internal/webdist/dist
	cp -R ../web/dist internal/webdist/dist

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

# 从完整路由装配重新生成 docs/api/openapi.yaml；需与路由/权限契约同步提交。
openapi:
	UPDATE_OPENAPI=1 go test ./internal/bootstrap -run '^TestOpenAPIContract$$' -count=1
