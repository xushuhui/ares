# Run golangci-lint
lint:
    golangci-lint run ./...

# Format Go code with gofumpt
fmt:
    gofumpt -w .

# Apply modernize analyzer fixes
fix:
    go run golang.org/x/tools/go/analysis/passes/modernize/cmd/modernize@latest -fix ./...
