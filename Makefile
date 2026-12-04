.PHONY: all fmt vet golangci lint test fuzz cover demo mutation install
MIN_COVER ?= 95
MIN_EFFICACY_DOMAIN ?= 100
MIN_EFFICACY_ADAPTERS ?= 90
BIN := bin/cx9-goroutine-leak-hunter

all: lint test demo

fmt:
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "gofmt:"; echo "$$out"; exit 1; fi

vet:
	go vet ./...

# En CI lo corre golangci-lint-action; localmente, si está instalado.
golangci:
	@if command -v golangci-lint >/dev/null; then golangci-lint run ./...; else echo "golangci-lint no instalado: se omite"; fi

lint: fmt vet golangci

test:
	go test -race -count=1 ./...

fuzz:
	go test ./internal/adapters -run '^$$' -fuzz FuzzParseProfile -fuzztime 30s

cover:
	go test -count=1 -coverprofile=cover.out -coverpkg=./internal/... ./...
	@total="$$(go tool cover -func=cover.out | awk '/^total:/ {sub("%","",$$3); print $$3}')"; \
	echo "cobertura total: $$total%"; \
	awk -v t="$$total" -v m="$(MIN_COVER)" 'BEGIN { exit !(t >= m) }' || { echo "debajo de $(MIN_COVER)%"; exit 1; }

demo:
	go build -o $(BIN) ./cmd/cx9-goroutine-leak-hunter
	scripts/check-demo.sh $(BIN)

mutation:
	scripts/mutation.sh $(MIN_EFFICACY_DOMAIN) $(MIN_EFFICACY_ADAPTERS)

install:
	go install ./cmd/cx9-goroutine-leak-hunter
