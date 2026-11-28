FROM golang:alpine AS builder
WORKDIR /workspace
COPY go.mod ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /out/observer ./cmd/observer && \
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /out/benchmark ./cmd/benchmark

FROM alpine:3.21
RUN apk add --no-cache ca-certificates && adduser -D -u 65532 nonroot
USER 65532:65532
WORKDIR /app
COPY --from=builder /out/observer /app/observer
COPY --from=builder /out/benchmark /app/benchmark
EXPOSE 8080
ENTRYPOINT ["/app/observer"]
