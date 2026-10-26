#!/usr/bin/env bash
#
# The gate: build, race-enabled tests, lint, the Hermes plugin's Python tests,
# the helper's Swift tests and a secret scan. Run it before every commit.
set -euo pipefail

cd "$(dirname "$0")/.."

for tool in golangci-lint gitleaks; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "$tool is required: brew install $tool" >&2
    exit 1
  fi
done

go build ./...
go test -race ./...
golangci-lint run ./...
if [ -d integrations/hermes/sigillum-inbox ]; then
  python3 -I -m unittest discover -s integrations/hermes/sigillum-inbox -p 'test_*.py'
fi
if [ -f helper/Package.swift ]; then
  swift test --package-path helper
fi
gitleaks git --redact --no-banner .
echo "check ok"
