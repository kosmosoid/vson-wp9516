.PHONY: build build-all vet clean install-macos install-linux

BINARY := bin/wp9516
DIST := dist

build:
	mkdir -p bin
	go build -o $(BINARY) ./cmd/wp9516

build-all:
	mkdir -p $(DIST)
	go build -o $(DIST)/wp9516-darwin-$$(go env GOARCH) ./cmd/wp9516
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o $(DIST)/wp9516-linux-amd64 ./cmd/wp9516
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o $(DIST)/wp9516-linux-arm64 ./cmd/wp9516
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o $(DIST)/wp9516-windows-amd64.exe ./cmd/wp9516
	CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build -o $(DIST)/wp9516-windows-arm64.exe ./cmd/wp9516

vet:
	go vet ./...

install-macos:
	./cups/install-macos.sh

install-linux:
	./cups/install-linux.sh

clean:
	rm -rf bin $(DIST)
