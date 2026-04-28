#!/usr/bin/env python3
"""Run the Python graphify implementation against each fixture and write
normalized golden output files for the Go port to diff against.

Layout produced under ./testdata/golden/:

  pure/
    make_id.json            input/output table for graphify.extract._make_id
    normalize_id.json       input/output table for graphify.build._normalize_id
    sanitize_label.json     input/output table for graphify.security.sanitize_label
    validate.json           input/output table for graphify.validate.validate_extraction
    file_hash.json          input/output table for graphify.cache.file_hash
    dedup_by_label.json     input/output table for graphify.build.deduplicate_by_label
  single_python/, single_java/, corpus_simple/
    detect.json             projected to Go reduced-scope shape
    extract.json            output of extract([...])
    graph.json              output of build_from_json(extract(...))

Run from the parent project root (where the Python venv is):

  .venv/bin/python ./scripts/generate_golden.py

Re-run only when intentionally changing the Python implementation's behavior.
"""

from __future__ import annotations

import base64
import json
import os
import shutil
import sys
import tempfile
from pathlib import Path

from graphify.build import _normalize_id, build_from_json, deduplicate_by_label
from graphify.cache import file_hash
from graphify.detect import detect
from graphify.extract import _make_id, extract
from graphify.security import sanitize_label
from graphify.validate import validate_extraction

HERE = Path(__file__).resolve().parent
GO_ROOT = HERE.parent
FIXTURES = GO_ROOT / "testdata" / "fixtures"
GOLDEN = GO_ROOT / "testdata" / "golden"
PROJECT_ROOT = GO_ROOT.parent

sys.path.insert(0, str(PROJECT_ROOT))


sys.path.insert(0, str(HERE))
from normalize import normalize  # noqa: E402


def _write(path: Path, data) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    text = json.dumps(data, indent=2, ensure_ascii=False) + "\n"
    path.write_text(text, encoding="utf-8")
    print(f"  wrote {path.relative_to(GO_ROOT)}")


# ── pure-function tables ─────────────────────────────────────────────────────


def _gen_simple(name: str, fn) -> None:
    spec = json.loads(
        (FIXTURES / "pure" / f"{name}.inputs.json").read_text(encoding="utf-8")
    )
    for case in spec["cases"]:
        case["expected"] = fn(case["args"])
    _write(GOLDEN / "pure" / f"{name}.json", spec)


def _gen_validate() -> None:
    spec = json.loads(
        (FIXTURES / "pure" / "validate.inputs.json").read_text(encoding="utf-8")
    )
    for case in spec["cases"]:
        case["expected"] = list(validate_extraction(case["extraction"]))
    _write(GOLDEN / "pure" / "validate.json", spec)


def _gen_file_hash() -> None:
    """Materialize each case's content to a temp file and capture the hash.

    Hash is taken with root=tmpdir so the relative path used in hashing matches
    `filename` exactly. This makes the table portable across machines.
    """
    spec = json.loads(
        (FIXTURES / "pure" / "file_hash.inputs.json").read_text(encoding="utf-8")
    )
    with tempfile.TemporaryDirectory() as td:
        root = Path(td)
        for case in spec["cases"]:
            target = root / case["filename"]
            target.parent.mkdir(parents=True, exist_ok=True)
            if "content_b64" in case:
                target.write_bytes(base64.b64decode(case["content_b64"]))
            else:
                target.write_text(case["content"], encoding="utf-8")
            case["expected"] = file_hash(target, root)
    _write(GOLDEN / "pure" / "file_hash.json", spec)


def _gen_dedup_by_label() -> None:
    spec = json.loads(
        (FIXTURES / "pure" / "dedup_by_label.inputs.json").read_text(encoding="utf-8")
    )
    for case in spec["cases"]:
        # deduplicate_by_label mutates inputs; use deep copies via json round-trip
        nodes = json.loads(json.dumps(case["nodes"]))
        edges = json.loads(json.dumps(case["edges"]))
        out_nodes, out_edges = deduplicate_by_label(nodes, edges)
        case["expected"] = {"nodes": out_nodes, "edges": out_edges}
    _write(GOLDEN / "pure" / "dedup_by_label.json", spec)


def gen_pure() -> None:
    print("[pure functions]")
    _gen_simple("make_id", lambda args: _make_id(*args))
    _gen_simple("normalize_id", lambda args: _normalize_id(*args))
    _gen_simple("sanitize_label", lambda args: sanitize_label(*args))
    _gen_validate()
    _gen_file_hash()
    _gen_dedup_by_label()


# ── corpus-driven goldens ────────────────────────────────────────────────────


def _project_detect_to_go_shape(detected: dict) -> dict:
    """Drop fields the Go reduced-scope port doesn't emit.

    Per spec section 5: the Go Detect output is
        { "files": {"code": [...]},
          "total_files": int,
          "skipped_sensitive": [...],
          "graphifyignore_patterns": int }

    Python additionally returns total_words/needs_graph/warning and
    document/paper/image/video file buckets. Drop all of those, and
    recompute total_files as len(files.code).
    """
    code = detected.get("files", {}).get("code", [])
    return {
        "files": {"code": code},
        "total_files": len(code),
        "skipped_sensitive": detected.get("skipped_sensitive", []),
        "graphifyignore_patterns": detected.get("graphifyignore_patterns", 0),
    }


def _run_corpus(name: str) -> None:
    src = FIXTURES / name
    dst = GOLDEN / name
    if not src.is_dir():
        return

    print(f"[corpus] {name}")

    # detect()
    detected = detect(src)
    detected_go = _project_detect_to_go_shape(detected)
    detected_norm = normalize(detected_go, src)
    _write(dst / "detect.json", detected_norm)

    # extract() — pass paths relative to the fixture root for stable IDs.
    rel_files = sorted(
        (
            Path(p).resolve().relative_to(src.resolve())
            for p in detected["files"].get("code", [])
        ),
        key=str,
    )
    if not rel_files:
        print("  no code files; skipping extract/graph")
        return

    cwd = Path.cwd()
    try:
        os.chdir(src)
        extraction = extract([Path(p) for p in rel_files], cache_root=Path("."))
    finally:
        os.chdir(cwd)

    extraction_norm = normalize(extraction, src)
    _write(dst / "extract.json", extraction_norm)

    # build_from_json()
    G = build_from_json(extraction)
    from networkx.readwrite import json_graph

    try:
        graph_data = json_graph.node_link_data(G, edges="links")
    except TypeError:
        graph_data = json_graph.node_link_data(G)
    graph_norm = normalize(graph_data, src)
    _write(dst / "graph.json", graph_norm)


def main() -> int:
    if GOLDEN.exists():
        shutil.rmtree(GOLDEN)
    GOLDEN.mkdir(parents=True, exist_ok=True)
    gen_pure()
    for name in sorted(
        p.name for p in FIXTURES.iterdir() if p.is_dir() and p.name != "pure"
    ):
        _run_corpus(name)
    print("done.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
