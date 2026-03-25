# proxy-scan — Makefile

APP     := proxy-scan
CMD     := ./cmd/server
BINARY  := $(APP).exe

.PHONY: all build run dev tidy clean

all: build

build:
	go build -o $(BINARY) $(CMD)

run: build
	./$(BINARY)

dev:
	go run $(CMD)/main.go

tidy:
	go mod tidy

clean:
	del /Q $(BINARY) 2>nul || true
