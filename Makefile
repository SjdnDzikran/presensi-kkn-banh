.PHONY: kkn logbook all build migrate-up docker \
	db-init db-add-user db-list-users db-remove-user

BINARY=presensi

kkn:
	go run ./cmd/presensi kkn

logbook:
	go run ./cmd/presensi logbook

all:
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

db-init:
	go run ./cmd/presensi db init

db-add-user:
	@set -a; \
	[ -f .env ] && . ./.env; \
	set +a; \
	go run ./cmd/presensi db add-user $(filter-out $@,$(MAKECMDGOALS))

db-list-users:
	@set -a; \
	[ -f .env ] && . ./.env; \
	set +a; \
	go run ./cmd/presensi db list-users

db-remove-user:
	@set -a; \
	[ -f .env ] && . ./.env; \
	set +a; \
	go run ./cmd/presensi db remove-user $(filter-out $@,$(MAKECMDGOALS))
