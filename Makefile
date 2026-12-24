.PHONY: build format fmt clean

build:
	mkdir -p build
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o build/domwisp ./cmd/domwisp

format:
	gofmt -w *.go cmd core worker

fmt: format

clean:
	$(RM) build/domwisp
