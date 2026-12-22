# 多阶段构建：编译用官方 Go 镜像，运行用最小镜像。
# 依赖均为纯 Go（SQLite 使用 modernc/glebarez，不依赖 cgo），可静态编译。
FROM golang:1.27-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -H -u 10001 app

WORKDIR /app
COPY --from=build /out/server /usr/local/bin/server
COPY configs ./configs

ENV TZ=Asia/Shanghai \
    STOCK_DATA_DIR=/app/data

RUN mkdir -p /app/data && chown -R app:app /app
USER app

EXPOSE 8080
ENTRYPOINT ["server"]
