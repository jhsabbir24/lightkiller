#!/bin/sh
# Builds the Windows installer. Needs Go and: go install github.com/tc-hib/go-winres@latest
set -e
go test .
"$(go env GOPATH)/bin/go-winres" make --arch amd64
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o "${1:-LightKiller-Setup.exe}" .
