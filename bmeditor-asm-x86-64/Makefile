TARGETS ?= linux/amd64 linux/arm64 windows/amd64 darwin/amd64 darwin/arm64
FILES := README.md CHANGELOG.md LICENSE THIRD_PARTY_NOTICES.md icon.svg

.PHONY: dist clean windows-asm-lsp

windows-asm-lsp:
	@case "$$(uname -s)" in MINGW*|MSYS*|CYGWIN*) ;; *) echo "Run this target on Windows to compile the Windows asm-lsp binary." >&2; exit 1 ;; esac
	cargo install asm-lsp --version 0.10.1 --root build/asm-lsp-cargo
	mkdir -p vendor
	cp build/asm-lsp-cargo/bin/asm-lsp.exe vendor/asm-lsp-windows-amd64.exe

dist:
	rm -rf dist
	$(if $(wildcard package-lock.json),npm ci,npm install) --no-audit --no-fund
	npm run build
	@for c in $(wildcard bmext/cmd/*); do for t in $(TARGETS); do \
		os=$${t%/*}; arch=$${t#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		echo "go build $$c $$os/$$arch"; \
		name=$${c##*/}; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "-s -w" -o dist/bin/$$name-$$os-$$arch$$ext ./$$c || exit 1; \
	done; done
	@if test -f vendor/asm-lsp-windows-amd64.exe; then \
		cp vendor/asm-lsp-windows-amd64.exe dist/bin/asm-lsp-windows-amd64.exe; \
	fi
	cp $(FILES) dist/
	node -e "const m = require('./bmext.json'); delete m.build; require('fs').writeFileSync('dist/bmext.json', JSON.stringify(m, null, 2) + '\n')"

clean:
	rm -rf dist node_modules *.zip
