.PHONY: kkn logbook all cron build docker \
	dkrn dkrn-cron

BINARY=presensi

kkn:
	@set -a; \
	[ -f .env ] && . ./.env; \
	set +a; \
	go run ./cmd/presensi kkn

logbook:
	@set -a; \
	[ -f .env ] && . ./.env; \
	set +a; \
	go run ./cmd/presensi logbook

all:
	@set -a; \
	[ -f .env ] && . ./.env; \
	set +a; \
	go run ./cmd/presensi all

# One-shot run designed for CI (GitHub Actions): waits a random
# village_wait_min..village_wait_max minutes before each village,
# then runs schedule.command (kkn by default, or CRON_COMMAND).
cron:
	@set -a; \
	[ -f .env ] && . ./.env; \
	set +a; \
	go run ./cmd/presensi cron

build:
	CGO_ENABLED=0 go build -o $(BINARY) ./cmd/presensi

docker:
	docker build -t $(BINARY) .

dkrn:
	docker run --rm -v $(PWD)/config.yaml:/app/config.yaml $(BINARY) all

dkrn-cron:
	docker rm -f presensi 2>/dev/null; \
	docker run -d --name presensi --restart always \
		--env-file .env \
		-v $(PWD)/config.yaml:/app/config.yaml \
		-v $(PWD)/reports:/app/reports \
		$(BINARY)
