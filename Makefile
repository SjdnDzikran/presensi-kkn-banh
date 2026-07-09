.PHONY: kkn logbook all build migrate-up docker \
	tambah-mahasiswa daftar-mahasiswa hapus-mahasiswa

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

build:
	CGO_ENABLED=0 go build -o $(BINARY) ./cmd/presensi

migrate-up:
	@set -a; \
	[ -f .env ] && . ./.env; \
	set +a; \
	go run ./cmd/migrateup

docker:
	docker build -t $(BINARY) .

dkrn:
	docker run --rm -v $(PWD)/config.yaml:/app/config.yaml $(BINARY) all

dkrn-cron:
	docker run -d --name presensi --restart unless-stopped \
		-v $(PWD)/config.yaml:/app/config.yaml \
		-v $(PWD)/logs:/app/logs \
		$(BINARY)

tambah-mahasiswa:
	@set -a; \
	[ -f .env ] && . ./.env; \
	set +a; \
	go run ./cmd/presensi db tambah

daftar-mahasiswa:
	@set -a; \
	[ -f .env ] && . ./.env; \
	set +a; \
	go run ./cmd/presensi db daftar

hapus-mahasiswa:
	@set -a; \
	[ -f .env ] && . ./.env; \
	set +a; \
	go run ./cmd/presensi db hapus
