export PKG_CONFIG_PATH := $(CURDIR)/third_party/pdfium

# Where `make install` puts readify (per-user by default, no sudo needed).
PREFIX ?= $(HOME)/.local
BINDIR  := $(PREFIX)/bin
LIBDIR  := $(PREFIX)/lib/readify
APPDIR  := $(PREFIX)/share/applications
ICONDIR := $(PREFIX)/share/icons/hicolor/scalable/apps

.PHONY: build run test vet pdfium install uninstall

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

# install: the `readify` command, its copy of PDFium (found next to the
# program, so this project folder can move or go away), and a launcher
# entry with an icon that also offers readify for PDF files.
install: third_party/pdfium/pdfium.pc
	CGO_LDFLAGS='-Wl,-rpath,$$ORIGIN/../lib/readify' go build -trimpath -o bin/readify-install ./cmd/readify
	install -d $(BINDIR) $(LIBDIR) $(APPDIR) $(ICONDIR)
	install -m 644 third_party/pdfium/lib/libpdfium.so $(LIBDIR)/libpdfium.so
	install -m 755 bin/readify-install $(BINDIR)/readify
	install -m 644 assets/readify.desktop $(APPDIR)/readify.desktop
	install -m 644 assets/readify.svg $(ICONDIR)/readify.svg
	-update-desktop-database -q $(APPDIR) 2>/dev/null
	-gtk-update-icon-cache -q -t $(PREFIX)/share/icons/hicolor 2>/dev/null
	@rm -f bin/readify-install
	@echo "Installed: run 'readify' (or 'readify book.pdf'), or find readify in your app menu."

# uninstall removes what install added. Your library, notes and reading
# positions (~/.local/share/pdfreader, ~/.config/pdfreader) are kept.
uninstall:
	rm -f $(BINDIR)/readify $(APPDIR)/readify.desktop $(ICONDIR)/readify.svg
	rm -rf $(LIBDIR)
	-update-desktop-database -q $(APPDIR) 2>/dev/null
	@echo "Removed readify (your library and notes are kept)."
