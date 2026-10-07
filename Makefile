# TeamVault / FileVault build helpers.

PROTOC      ?= protoc
PROTO_FILES := auth/v1/auth.proto file/v1/file.proto version/v1/version.proto \
               team/v1/team.proto conflict/v1/conflict.proto audit/v1/audit.proto

.PHONY: proto build test test-integration vet fmt up down logs clean

proto:
	@mkdir -p gen
	cd proto && $(PROTOC) -I . \
		--go_out=../gen --go_opt=paths=source_relative \
		--go-grpc_out=../gen --go-grpc_opt=paths=source_relative \
		$(PROTO_FILES)

build:
	go build ./...

test:
	go test ./...

test-integration:
	go test -tags=integration -timeout 10m -v ./test/integration/...

vet:
	go vet ./...

fmt:
	gofmt -w .

up:
	docker compose up --build -d

down:
	docker compose down -v

logs:
	docker compose logs -f

clean:
	go clean ./...
