BIN := bin/google

.PHONY: all build test vet fmt-check check clean

all: check

build:
	go build -o $(BIN) ./cmd/google

test:
	go test ./...

vet:
	go vet ./...

fmt-check:
	@files=$$(gofmt -l .); if [ -n "$$files" ]; then printf '%s\n' "$$files"; exit 1; fi

check: fmt-check vet test build

clean:
	rm -rf bin data/out data/debug
