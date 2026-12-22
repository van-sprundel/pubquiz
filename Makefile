.PHONY: dev generate build test clean

generate:
	templ generate

dev:
	air

build: generate
	go build -o ./bin/pubquiz ./cmd/server

test: generate
	go test -race ./...

clean:
	rm -rf ./bin ./tmp
