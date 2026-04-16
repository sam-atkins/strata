# Show available recipes
default:
    @just --list

# Add missing and remove unused modules
tidy:
    go mod tidy
    cd op && go mod tidy

# Format Go source files
fmt:
    go fmt ./...
    cd op && go fmt ./...

# Lint with go vet and golangci-lint
lint:
    go vet ./...
    golangci-lint run --fix
    cd op && go vet ./...

# Run tests
test:
    go test ./...
    cd op && go test ./...

# Run tests with coverage
cover:
    go test -cover ./...

# Run lint, fmt, and test
check: lint fmt test
