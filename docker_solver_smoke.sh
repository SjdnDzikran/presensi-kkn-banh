#!/bin/sh

set -eu

IMAGE_TAG="${IMAGE_TAG:-presensi-docker-smoke}"

docker build -t "$IMAGE_TAG" . >/dev/null

output="$(docker run --rm "$IMAGE_TAG" invalid-command 2>&1 || true)"

printf '%s\n' "$output"

if printf '%s' "$output" | grep -q "captcha solver not available"; then
  printf 'solver startup warning is still present\n' >&2
  exit 1
fi

if printf '%s' "$output" | grep -q "symbol not found"; then
  printf 'dynamic loader symbol errors are still present\n' >&2
  exit 1
fi
