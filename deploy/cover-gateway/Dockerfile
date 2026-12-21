# syntax=docker/dockerfile:1
FROM golang:1.25-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY internal ./internal
COPY cmd/cover-gateway ./cmd/cover-gateway
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/cover-gateway ./cmd/cover-gateway

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=builder /out/cover-gateway /app/cover-gateway
RUN mkdir -p /app/data
VOLUME ["/app/data"]
EXPOSE 8787
ENTRYPOINT ["/app/cover-gateway"]
