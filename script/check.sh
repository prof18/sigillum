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
  # The plugin needs Python 3.11+ (tomllib), like Hermes itself; PATH order
  # can put an older system python3 first.
  py=""
  for candidate in python3.14 python3.13 python3.12 python3.11 python3; do
    if command -v "$candidate" >/dev/null 2>&1 && "$candidate" -c 'import tomllib' 2>/dev/null; then
      py="$candidate"
      break
    fi
  done
  if [ -z "$py" ]; then
    echo "Python 3.11+ is required for the Hermes plugin tests: brew install python" >&2
    exit 1
  fi
  "$py" -I -m unittest discover -s integrations/hermes/sigillum-inbox -p 'test_*.py'
fi
if [ -f helper/Package.swift ]; then
  swift test --package-path helper
fi
gitleaks git --redact --no-banner .
echo "check ok"
