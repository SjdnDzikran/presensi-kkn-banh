FROM golang:1.23-alpine AS builder
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o presensi ./cmd/presensi

FROM alpine:3.19
RUN apk add --no-cache ca-certificates tzdata dcron
ENV TZ=Asia/Jakarta

WORKDIR /app
COPY --from=builder /build/presensi .
COPY crontab cron-run.sh ./
COPY docker-entrypoint.sh /entrypoint.sh

RUN chmod +x /entrypoint.sh /app/cron-run.sh && \
    mkdir -p /app/reports /app/logs && \
    crontab crontab && \
    rm crontab

ENTRYPOINT ["/entrypoint.sh"]
