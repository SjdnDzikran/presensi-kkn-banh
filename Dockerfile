FROM golang:1.23-alpine AS builder
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o presensi ./cmd/presensi

FROM alpine:3.19
RUN apk add --no-cache ca-certificates tzdata
ENV TZ=Asia/Jakarta

WORKDIR /app
COPY --from=builder /build/presensi .
COPY config.yaml .
RUN mkdir -p /app/reports /app/logs

ENTRYPOINT ["/app/presensi"]
CMD ["schedule"]
