VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

# Other work runs on the same machine: few at a time.
JOBS ?= 4
export GOMAXPROCS ?= $(JOBS)
GOTEST := nice go test -p $(JOBS) -parallel $(JOBS)

# The race detector watches our code and every other package, but not the inside of SQLite: that is C translated to Go, a
# memory access per instruction, and watching it took most of the time.
RACE := -race -gcflags=modernc.org/sqlite/lib=-race=false -gcflags=modernc.org/libc/...=-race=false \
	-gcflags=modernc.org/memory=-race=false

.PHONY: build web demo dev check test race fuzz test-kernel measure e2e licenses

build: web
	CGO_ENABLED=0 go build -trimpath -tags webembed -ldflags "$(LDFLAGS)" -o bin/phonehome ./cmd/phonehome
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/phonehome-feeder ./cmd/phonehome-feeder
	CGO_ENABLED=0 go build -trimpath -o bin/demo ./cmd/demo

web: web/node_modules
	cd web && npm run build

web/node_modules: web/package-lock.json
	cd web && npm ci --no-audit --no-fund
	touch $@

demo: build
	scripts/demo

# The page with live reload on port 5176, against a running `make demo`.
dev: web/node_modules
	cd web && npm run dev

check: web/node_modules
	test -z "$$(gofmt -l cmd internal web/embed.go web/embed_placeholder.go)"
	go vet ./...
	cd web && npm run check
	cd web && npm run build
	go run ./internal/licenses/generate -check

# The licence texts of everything that is built in (internal/licenses). Run it after a dependency changed and commit the result.
licenses: web
	go run ./internal/licenses/generate

test:
	$(GOTEST) ./...

race:
	$(GOTEST) $(RACE) -timeout 20m ./...

fuzz:
	nice go test -parallel 2 ./internal/dnsread -run xxx -fuzz FuzzPacket -fuzztime 60s
	nice go test -parallel 2 ./internal/ctnl -run xxx -fuzz FuzzParseFlow -fuzztime 60s

# Against the real kernel of this machine, in namespaces of its own: needs unshare, but neither root nor a network.
test-kernel:
	CGO_ENABLED=0 go build -trimpath -o bin/phonehome-feeder ./cmd/phonehome-feeder
	go test -c -o bin/nettest ./internal/nettest
	PHONEHOME_NETNS=1 PHONEHOME_FEEDER=$(CURDIR)/bin/phonehome-feeder unshare -Urn bin/nettest -test.v

e2e/node_modules: e2e/package-lock.json
	cd e2e && npm ci --no-audit --no-fund
	touch $@

e2e: build e2e/node_modules
	cd e2e && npx playwright test

# Processor time and memory of the feeder with a filled table. Only meaningful on a quiet machine, so it shows the load.
measure:
	CGO_ENABLED=0 go build -trimpath -o bin/phonehome-feeder ./cmd/phonehome-feeder
	go test -c -o bin/nettest ./internal/nettest
	@for x in "1500 20000" "20000 20000" "65536 20000" "65536 100000"; do set -- $$x; uptime; \
		PHONEHOME_NETNS=1 PHONEHOME_FEEDER=$(CURDIR)/bin/phonehome-feeder ENTRIES=$$1 LIMIT=$$2 unshare -Urn bin/nettest -test.v -test.run TestMeasure | grep -E 'MEASURED|FAIL|panic' || exit 1; done

# Further rules of a checkout, if it has any (*.mk beside this file).
-include $(wildcard *.mk)
