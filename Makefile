.PHONY: test build cross
test:
	go test ./...
	go vet ./...
build:
	go build -trimpath -o bin/elitemail .
cross:
	@set -e; for os in darwin linux; do for arch in amd64 arm64; do \
	echo "$$os/$$arch"; CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -buildvcs=false -trimpath -ldflags="-s -w" -o bin/elitemail-$$os-$$arch .; \
	done; done
