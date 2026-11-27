BIN := bin/parity
DEMO := examples/exec-demo

.PHONY: build test vet fmt check demo demo-fail

build:
	go build -trimpath -o $(BIN) ./cmd/parity

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

check: vet test
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

demo: build
	./$(BIN) gate --root $(DEMO) --unit demo-echo

demo-fail: build
	-./$(BIN) gate --root $(DEMO) --unit demo-mismatch