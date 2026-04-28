# graphify-go

Reduced-scope Go port of [graphify](../). Supports Python + Java extraction,
plus four query tools (`path`, `neighbors`, `explain`, `query`) exposed via
CLI and an MCP stdio server.

See [`../PORTING_IMPLEMENTATION_SPEC.md`](../PORTING_IMPLEMENTATION_SPEC.md)
for behavioral contracts and migration phases.

## Layout

```
cmd/graphify/        # CLI entrypoint
internal/            # implementation (filled in per migration phase)
testdata/
  fixtures/          # inputs to test against
    pure/            # pure-function I/O tables (MakeID, NormalizeID, ...)
    single_python/   # one .py file
    single_java/     # one .java file
    corpus_simple/   # multi-file Python+Java corpus (cross-file resolution)
  golden/            # normalized outputs from the Python implementation
scripts/
  normalize.py       # canonicalize any extraction or graph JSON
  generate_golden.py # run Python pipeline on each fixture, write goldens
  parity.sh          # diff Go output against goldens (used after Phase 1+)
```

## Phase 0 status

- [x] Go module + stub binary
- [x] Fixture corpus (Python + Java)
- [x] Pure-function fixture tables
- [x] Normalizer
- [x] Golden generator (runs Python implementation)
- [ ] `internal/graph` round-trip — Phase 1

## Regenerating goldens

From the parent project root (where the Python venv lives):

```sh
.venv/bin/python graphify-go/scripts/generate_golden.py
```

This produces `graphify-go/testdata/golden/<fixture>/...`. Goldens are
checked in; regenerate only when the Python implementation's behavior
intentionally changes.

## Normalization

Both the generator and the future Go parity harness pipe output through
`scripts/normalize.py`, which:

- Renames `links` → `edges` (NetworkX legacy).
- Sorts nodes by `id`.
- Sorts edges by `(source, target, relation, source_location)`.
- Recursively sorts keys within every JSON object.
- Rewrites absolute `source_file` paths to forward-slash paths relative
  to the fixture corpus root.
- Strips fields that are non-deterministic across runs/machines
  (currently: none — listed here so future fields are explicit).

The result is byte-stable and language-independent — Go output diffed
against the golden should be empty.
