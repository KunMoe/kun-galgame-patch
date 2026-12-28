.PHONY: dev build start test vet format tidy clean migrate-up migrate-down migrate-status generate

# Development with hot-reload (requires: go install github.com/air-verse/air@latest)
dev:
	air

# Build the server binary
build:
	go build -o ./build/server ./cmd/server

# Run the built binary
start:
	./build/server

# Run tests
test:
	go test ./...

# Run go vet
vet:
	go vet ./...

# Format code
format:
	gofmt -w -s .

# Tidy modules
tidy:
	go mod tidy

# Clean build artifacts
clean:
	rm -rf ./build ./tmp

# Apply every pending migration
migrate-up:
	go run ./cmd/migrate up

# Roll back the last migration
migrate-down:
	go run ./cmd/migrate down

# List the migrations and when each was applied
migrate-status:
	go run ./cmd/migrate status

# Regenerate the sqlc packages after changing a query or a migration, and the
# OpenAPI document after changing an operation
generate:
	go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.32.0 generate
	go run ./cmd/openapi > openapi/site.yaml.tmp && mv openapi/site.yaml.tmp openapi/site.yaml

# Update dependencies
update:
	go get -u ./... && go mod tidy && go mod verify

# Build for production (static, stripped)
build-prod:
	CGO_ENABLED=0 go build -ldflags="-s -w" -o ./build/server ./cmd/server
