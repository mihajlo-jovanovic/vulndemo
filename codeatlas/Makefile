PYTHON ?= ../.venv/bin/python

.PHONY: build version golden parity test clean

build:
	go build ./...

version: build
	go run ./cmd/graphify --version

# Regenerate testdata/golden/ from the Python implementation.
# Re-run only when the Python behavior intentionally changes.
golden:
	$(PYTHON) scripts/generate_golden.py

# Diffs Go output against the golden files generated from Python.
# Covers pure-function tables (make_id, normalize_id, sanitize_label,
# validate, file_hash, dedup_by_label) plus corpus parity for detect,
# build, and Python AST extraction. Java extract parity lands in Phase 3.
parity:
	go test ./internal/build/... ./internal/detect/... ./internal/extract/... -run "Parity|GoldenTable" -count=1

test:
	go test ./...

clean:
	go clean ./...
	rm -rf testdata/golden/__pycache__ scripts/__pycache__
