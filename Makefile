.PHONY: check lint test race coverage upstream bench fuzz

check: lint test race

lint:
	@files=$$(gofmt -l .) || exit 1; \
	if [ -n "$$files" ]; then echo "Run gofmt on:"; echo "$$files"; exit 1; fi
	go mod tidy -diff
	go mod verify
	go vet ./...

test:
	go test -count=1 ./...

race:
	go test -race -count=1 ./...

coverage:
	go test -count=1 -coverpkg=./... -coverprofile=coverage.out ./...
	@go tool cover -func=coverage.out | tail -n 1

upstream:
	go mod download
	python3 validation/upstream.py -count=1

bench:
	go test -run '^$$' -bench '^(BenchmarkRules|BenchmarkLargeEnv)$$' -benchmem -cpu=1 -benchtime=200ms -count=5 ./tests

fuzz:
	go test -run '^$$' -fuzz '^FuzzFilterParity$$' -fuzztime=30s -parallel=4 ./tests
