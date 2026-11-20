export PKG_CONFIG_PATH := $(CURDIR)/third_party/pdfium

.PHONY: build run test vet pdfium

build: third_party/pdfium/pdfium.pc
	go build -o bin/readify ./cmd/readify

run: build
	./bin/readify $(FILE)

test: third_party/pdfium/pdfium.pc
	go test ./...

vet: third_party/pdfium/pdfium.pc
	go vet ./...

third_party/pdfium/pdfium.pc:
	./scripts/fetch-pdfium.sh

pdfium:
	./scripts/fetch-pdfium.sh
