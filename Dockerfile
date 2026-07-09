FROM golang:1.23-alpine AS builder
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o presensi ./cmd/presensi

FROM alpine:3.19
RUN apk add --no-cache ca-certificates tzdata dcron
ENV TZ=Asia/Jakarta

WORKDIR /app
COPY --from=builder /build/presensi .
COPY config.example.yaml /app/config.yaml
COPY crontab ./
COPY docker-entrypoint.sh /entrypoint.sh

RUN chmod +x /entrypoint.sh && \
    mkdir -p /app/reports /app/logs && \
    crontab crontab && \
    rm crontab

ENTRYPOINT ["/entrypoint.sh"]
