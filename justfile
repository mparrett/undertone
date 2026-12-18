staticcheck := "honnef.co/go/tools/cmd/staticcheck@2026.2.2"

# Runs a go test under node as js/wasm. go_js_wasm_exec hands the whole
# environment to the wasm program, which fails outright when it is large
# ("total length of command line and environment variables exceeds limit"),
# so it gets only what go needs.
wasm := 'env -i PATH="$PATH" HOME="$HOME" GOPATH="$(go env GOPATH)" GOCACHE="$(go env GOCACHE)" GOMODCACHE="$(go env GOMODCACHE)" GOOS=js GOARCH=wasm go test -exec "$(go env GOROOT)/lib/wasm/go_js_wasm_exec"'

test:
    go test ./...
    go test -tags audio_oto ./letgo
    {{wasm}} -run SeamDevice ./letgo
    {{wasm}} ./jsbind

# The engine and binding suites as a browser runs them: js/wasm under node, one
# thread that switches goroutines only when one blocks. CI runs only the seam
# test under wasm, so run this before a PR (just ready does). -short trims the
# widest test matrices, which wasm ran about ten times slower than native (as
# of 2026-11-19).
test-wasm:
    {{wasm}} -short ./engine ./letgo ./score ./jsbind

# Everything to run before opening a PR.
ready: test race lint test-wasm

# The grid page worked in a headless browser, muted: slots, the chain, follow,
# undo, the ghost, looping lanes. It waits on the playhead, so it is as long as
# the patterns it plays, and prints its time.
# It is CI's page job; not part of ready, as it needs a browser installed once:
# uvx playwright@1.65.2 install chromium
grid-test:
    uv run examples/grid/page_test.py

# The tests that share a synth between goroutines, under the race detector,
# as CI runs them. Only those: the detector slows rendering many times over,
# and the rest of the suite is single-threaded, where it has nothing to find.
race:
    go test -race -run Concurrent ./engine ./letgo

# Render speed per mood as a multiple of real time, and allocations per
# slice. `just bench Shots` runs one benchmark.
bench pattern=".":
    go test -run '^$' -bench '{{pattern}}' ./engine

# The same as wasm under node: what a browser runs, several times slower.
bench-wasm pattern=".":
    {{wasm}} -run '^$' -bench '{{pattern}}' ./engine

# vet and staticcheck, native and for the wasm packages, as CI runs them.
# staticcheck is installed natively first: `go run` under GOOS=js would build
# the checker for js too.
lint:
    go vet ./...
    go vet -tags audio_oto ./...
    GOOS=js GOARCH=wasm go vet ./cmd/undertone ./examples/designer ./examples/grid ./examples/studio ./webaudio ./internal/debugoverlay ./letgo ./jsbind
    GOBIN="$(go env GOPATH)/bin" go install {{staticcheck}}
    "$(go env GOPATH)/bin/staticcheck" ./...
    "$(go env GOPATH)/bin/staticcheck" -tags audio_oto ./...
    GOOS=js GOARCH=wasm "$(go env GOPATH)/bin/staticcheck" ./cmd/undertone ./examples/designer ./examples/grid ./examples/studio ./webaudio ./internal/debugoverlay ./letgo ./jsbind

# build the mood designer and serve it on localhost:{{port}}
designer port="8373": designer-build
    python3 examples/serve.py {{port}} designer

# build the sound studio and serve it on localhost:{{port}}
studio port="8374": studio-build
    python3 examples/serve.py {{port}} studio

studio-build:
    GOOS=js GOARCH=wasm go build -o examples/studio/main.wasm ./examples/studio
    cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" examples/studio/

designer-build:
    GOOS=js GOARCH=wasm go build -o examples/designer/main.wasm ./examples/designer
    cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" examples/designer/

# The studio and the designer built with TinyGo: about 2.5 MB of wasm where Go
# makes 6 (1.0 against 1.7 MB gzipped), rendering the same samples. Each
# overwrites the page's main.wasm and wasm_exec.js, so the Go recipes above
# switch back.

# build the sound studio with TinyGo and serve it on localhost:{{port}}
studio-tinygo port="8374": studio-build-tinygo
    python3 examples/serve.py {{port}} studio

# build the mood designer with TinyGo and serve it on localhost:{{port}}
designer-tinygo port="8373": designer-build-tinygo
    python3 examples/serve.py {{port}} designer

studio-build-tinygo: (_tinygo-page "studio")

designer-build-tinygo: (_tinygo-page "designer")

# -opt=2 trades some size for speed over TinyGo's default -opt=z. -no-debug
# drops the DWARF sections, without which TinyGo's wasm is larger than Go's.
# A page's wasm_exec.js must come from the toolchain that built its wasm.
_tinygo-page page:
    tinygo build -target wasm -opt=2 -no-debug -o examples/{{page}}/main.wasm ./examples/{{page}}
    cp "$(tinygo env TINYGOROOT)/targets/wasm_exec.js" examples/{{page}}/
