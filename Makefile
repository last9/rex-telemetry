BINARY := rex-block-telemetry
FILE   ?= testdata/sample.otlp.json

.PHONY: build test run view clean

build:
	go build -o $(BINARY) ./cmd/rex-block-telemetry

test:
	go test -v ./...

run: build
	./$(BINARY) inspect $(FILE)

view: build
	./$(BINARY) view $(FILE)

clean:
	rm -f $(BINARY)
