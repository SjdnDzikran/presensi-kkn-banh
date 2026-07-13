.PHONY: kkn logbook all build migrate-up docker \
	dkrn dkrn-cron \
	tambah-mahasiswa daftar-mahasiswa hapus-mahasiswa ubah-mahasiswa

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
	docker rm -f presensi 2>/dev/null; \
	docker run -d --name presensi --restart always \
		--env-file .env \
		-v $(PWD)/config.yaml:/app/config.yaml \
		-v $(PWD)/reports:/app/reports \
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
	go run ./cmd/presensi db hapus $(username)

ubah-mahasiswa:
	@set -a; \
	[ -f .env ] && . ./.env; \
	set +a; \
	go run ./cmd/presensi db ubah $(username)
