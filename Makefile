VERSION ?= $(shell git describe --tags --always 2>/dev/null | sed 's/^v//' || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build test icons dmg linux windows release clean
build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o dist/netbirdwatcher ./cmd/netbirdwatcher
test:
	go vet ./... && go test ./...
icons:
	python3 scripts/gen-icons.py
dmg:
	scripts/package-macos.sh $(VERSION)
linux:
	scripts/package-linux.sh $(VERSION)
windows:
	scripts/package-windows.sh $(VERSION)
release: test dmg linux windows
clean:
	rm -rf dist
