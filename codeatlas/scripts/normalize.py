#!/usr/bin/env python3
"""Canonicalize a graphify extraction or graph.json blob for golden-file diffs.

Operations applied (in order):
  1. Rename top-level "links" -> "edges" (NetworkX legacy compatibility).
  2. Rewrite absolute paths to forward-slash paths relative to a corpus root
     (passed via --root). Applied to every string value anywhere in the tree
     that resolves under the root. Strings that aren't absolute or don't
     resolve under the root are left unchanged.
  3. Optionally drop `rationale`-typed nodes and the edges that touch them.
     The reduced-scope Go port skips `_extract_python_rationale` per spec
     section 6, so goldens generated from the Python implementation must
     drop them to be comparable.
  4. For undirected graphs (top-level `directed: false`), canonicalize each
     edge's `source`/`target` to (min, max) alphabetically. The original
     direction is preserved in `_src`/`_tgt`. Without this, Go and Python
     iteration orders disagree and produce comparable-but-not-identical
     output.
  5. Sort nodes by `id`.
  6. Sort edges by (source, target, relation, source_location).
  7. Recursively sort keys within every JSON object.
  8. Pretty-print with 2-space indent and a trailing newline.

Output is byte-stable across machines and across language implementations.
"""
from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path
from typing import Any


def _maybe_relativize_string(value: str, root: Path) -> str:
    if not isinstance(value, str) or not value:
        return value
    # Cheap test: only consider strings that look like filesystem paths.
    if "/" not in value and "\\" not in value:
        return value
    try:
        p = Path(value)
    except (TypeError, ValueError):
        return value
    if not p.is_absolute():
        return value.replace("\\", "/")
    try:
        rel = p.resolve().relative_to(root.resolve())
    except (ValueError, OSError):
        return value.replace("\\", "/")
    return str(rel).replace("\\", "/")


def _relativize(obj: Any, root: Path) -> Any:
    if isinstance(obj, dict):
        return {k: _relativize(v, root) for k, v in obj.items()}
    if isinstance(obj, list):
        return [_relativize(x, root) for x in obj]
    if isinstance(obj, str):
        return _maybe_relativize_string(obj, root)
    return obj


def _sort_keys(obj: Any) -> Any:
    if isinstance(obj, dict):
        return {k: _sort_keys(obj[k]) for k in sorted(obj.keys())}
    if isinstance(obj, list):
        return [_sort_keys(x) for x in obj]
    return obj


def _edge_sort_key(edge: dict) -> tuple:
    return (
        str(edge.get("source", "")),
        str(edge.get("target", "")),
        str(edge.get("relation", "")),
        str(edge.get("source_location", "")),
    )


def _drop_rationale(data: dict) -> dict:
    nodes = data.get("nodes")
    if not isinstance(nodes, list):
        return data
    rationale_ids = {
        n.get("id")
        for n in nodes
        if isinstance(n, dict) and n.get("file_type") == "rationale"
    }
    if not rationale_ids:
        return data
    data["nodes"] = [n for n in nodes if n.get("id") not in rationale_ids]
    edges = data.get("edges")
    if isinstance(edges, list):
        data["edges"] = [
            e for e in edges
            if isinstance(e, dict)
            and e.get("source") not in rationale_ids
            and e.get("target") not in rationale_ids
        ]
    return data


def _canonicalize_undirected_endpoints(edges: list) -> list:
    for e in edges:
        if not isinstance(e, dict):
            continue
        s, t = e.get("source"), e.get("target")
        if isinstance(s, str) and isinstance(t, str) and s > t:
            e["source"], e["target"] = t, s
    return edges


def _sort_detect_lists(data: dict) -> None:
    """Sort detect-shaped lists alphabetically.

    Python's os.walk and Go's filepath.WalkDir return directory entries in
    different orders (filesystem-dependent vs. lexical), so detect outputs
    are stabilized in the normalizer instead of in the walker. Sorts
    ``files.<bucket>`` lists and ``skipped_sensitive`` in place.
    """
    files = data.get("files")
    if isinstance(files, dict):
        for bucket, items in list(files.items()):
            if isinstance(items, list) and all(isinstance(s, str) for s in items):
                files[bucket] = sorted(items)
    skipped = data.get("skipped_sensitive")
    if isinstance(skipped, list) and all(isinstance(s, str) for s in skipped):
        data["skipped_sensitive"] = sorted(skipped)


def normalize(data: Any, root: Path | None, drop_rationale: bool = True) -> Any:
    if root is not None:
        data = _relativize(data, root)

    if isinstance(data, dict):
        if "links" in data and "edges" not in data:
            data["edges"] = data.pop("links")

        if drop_rationale:
            data = _drop_rationale(data)

        is_undirected = data.get("directed") is False
        if is_undirected and isinstance(data.get("edges"), list):
            data["edges"] = _canonicalize_undirected_endpoints(data["edges"])

        if isinstance(data.get("nodes"), list):
            data["nodes"] = sorted(
                data["nodes"],
                key=lambda n: str(n.get("id", "")) if isinstance(n, dict) else "",
            )
        if isinstance(data.get("edges"), list):
            data["edges"] = sorted(
                data["edges"],
                key=lambda e: _edge_sort_key(e) if isinstance(e, dict) else ("",),
            )

        _sort_detect_lists(data)

    return _sort_keys(data)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("input", nargs="?", default="-", help="Input JSON file (default: stdin)")
    parser.add_argument("-o", "--output", default="-", help="Output file (default: stdout)")
    parser.add_argument(
        "--root",
        type=Path,
        default=None,
        help="Corpus root for path relativization. If omitted, paths are not rewritten.",
    )
    parser.add_argument(
        "--keep-rationale",
        action="store_true",
        help="Keep rationale-typed nodes and edges (default: drop, since the Go port skips rationale extraction).",
    )
    args = parser.parse_args()

    if args.input == "-":
        data = json.load(sys.stdin)
    else:
        with open(args.input, "r", encoding="utf-8") as f:
            data = json.load(f)

    normalized = normalize(data, args.root, drop_rationale=not args.keep_rationale)
    text = json.dumps(normalized, indent=2, ensure_ascii=False) + "\n"

    if args.output == "-":
        sys.stdout.write(text)
    else:
        with open(args.output, "w", encoding="utf-8") as f:
            f.write(text)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
