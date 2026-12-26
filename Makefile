.PHONY: build run test format fmt clean

build:
	mkdir -p build
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o build/domwisp ./cmd/domwisp

# Before make run, start python3 test-data/server.py and Caddy with Caddyfile.local.
run: build
	./build/domwisp worker --origin https://domwisp.test.local --config config.example.json

test:
	go test ./...

format:
	gofmt -w *.go cmd core worker

fmt: format

clean:
	$(RM) build/domwisp
