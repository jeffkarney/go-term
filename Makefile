UNAME_S := $(shell uname -s)
ifeq ($(UNAME_S),Linux)
	WAILS_TAGS := -tags webkit2_41
else
	WAILS_TAGS :=
endif

.PHONY: dev build test test-go test-frontend bindings clean

dev:
	wails dev $(WAILS_TAGS)

build:
	wails build $(WAILS_TAGS)

bindings:
	wails generate module $(WAILS_TAGS)

test: test-go test-frontend

test-go:
	go test -race -v ./internal/...
	go test $(WAILS_TAGS) ./...

test-frontend:
	cd frontend && npm test

clean:
	rm -rf build/bin frontend/dist
