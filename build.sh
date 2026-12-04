#!/usr/bin/env bash
set -euo pipefail

mkdir -p dist

echo "Ajetaan testit..."
go test ./...

echo "Käännetään Windows x64 (.exe)..."
GOOS=windows GOARCH=amd64 go build -ldflags="-s -w -H windowsgui" -o dist/Levysiivooja.exe ./cmd/spacesweeper

echo "Käännetään Windows ARM64 (.exe)..."
GOOS=windows GOARCH=arm64 go build -ldflags="-s -w -H windowsgui" -o dist/Levysiivooja-arm64.exe ./cmd/spacesweeper

echo "Valmis! Binäärit löytyvät dist/-kansiosta:"
ls -lh dist/
