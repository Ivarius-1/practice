#!/usr/bin/env bash
set -e
echo "Building controller..."
go build -o controller ./controller
echo "Building agent..."
go build -o agent ./agent
echo "Building payload..."
go build -o payload ./payload
echo "Done. Binaries: ./controller ./agent ./payload"
