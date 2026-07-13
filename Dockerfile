FROM alpine:3.19 AS deps
RUN apk add --no-cache ca-certificates wget
RUN mkdir -p /lib /ddddocr_weights && \
    wget -q -O /lib/libonnxruntime.so "https://huggingface.co/getcharzp/go-ocr/resolve/main/lib/onnxruntime_amd64.so" && \
    wget -q -O /ddddocr_weights/common.onnx "https://huggingface.co/getcharzp/go-ocr/resolve/main/ddddocr_weights/common.onnx" && \
    wget -q -O /ddddocr_weights/dict.txt "https://huggingface.co/getcharzp/go-ocr/resolve/main/ddddocr_weights/dict.txt"

FROM golang:1.24-bookworm AS builder
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o presensi ./cmd/presensi

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates tzdata libstdc++6 && rm -rf /var/lib/apt/lists/*
ENV TZ=Asia/Jakarta

WORKDIR /app
COPY --from=deps /lib/libonnxruntime.so /app/lib/libonnxruntime.so
COPY --from=deps /ddddocr_weights/ /app/ddddocr_weights/
COPY --from=builder /build/presensi .
COPY config.yaml .
RUN mkdir -p /app/reports /app/logs

ENTRYPOINT ["/app/presensi"]
CMD ["schedule"]
