#!/usr/bin/env python3
"""Validate and summarize data/clientgo_funcs.tsv (dulao5/tidb-rs#598, client-rust#43).

Usage:
    python3 scripts/check_clientgo_parity.py [--tsv data/clientgo_funcs.tsv] [--summary]
                                             [--check-rust /path/to/client-rust]
"""

import argparse
import os
import re
import sys
from collections import defaultdict

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DEFAULT_TSV = os.path.join(ROOT, "data", "clientgo_funcs.tsv")

HEADER = [
    "module", "pkg", "file", "symbol", "kind",
    "start_line", "end_line", "lines",
    "called_from_tidb", "status", "rust_loc", "fidelity",
    "impact", "priority", "note",
]

VALID_MODULES = {"client-go", "pd-client"}
VALID_KINDS = {"func", "method"}
VALID_CALLED = {"yes", "no"}
VALID_STATUSES = {"mapped", "gap", "X", "todo"}
VALID_FIDELITIES = {"L1", "L2", "L3"}
VALID_IMPACTS = {"correctness", "availability", "performance", "ops"}
VALID_PRIORITIES = {"P0", "P1", "P2"}

# Packages fully audited so far (must have zero `todo` rows — 46/46 = 100%).
AUDITED_PACKAGES = {
    ("client-go", "config"),
    ("client-go", "config/retry"),
    ("client-go", "error"),
    ("client-go", "internal/apicodec"),
    ("client-go", "internal/client"),
    ("client-go", "internal/client/mockserver"),
    ("client-go", "internal/kvrpc"),
    ("client-go", "internal/latch"),
    ("client-go", "internal/locate"),
    ("client-go", "internal/logutil"),
    ("client-go", "internal/mockstore/deadlock"),
    ("client-go", "internal/mockstore/mocktikv"),
    ("client-go", "internal/resourcecontrol"),
    ("client-go", "internal/unionstore"),
    ("client-go", "internal/unionstore/arena"),
    ("client-go", "internal/unionstore/art"),
    ("client-go", "internal/unionstore/rbt"),
    ("client-go", "kv"),
    ("client-go", "metrics"),
    ("client-go", "oracle"),
    ("client-go", "oracle/oracles"),
    ("client-go", "rawkv"),
    ("client-go", "testutils"),
    ("client-go", "tikv"),
    ("client-go", "tikvrpc"),
    ("client-go", "tikvrpc/interceptor"),
    ("client-go", "txnkv"),
    ("client-go", "txnkv/rangetask"),
    ("client-go", "txnkv/transaction"),
    ("client-go", "txnkv/txnlock"),
    ("client-go", "txnkv/txnsnapshot"),
    ("client-go", "txnkv/txnutil"),
    ("client-go", "util"),
    ("client-go", "util/async"),
    ("client-go", "util/codec"),
    ("client-go", "util/redact"),
    ("pd-client", "."),
    ("pd-client", "circuitbreaker"),
    ("pd-client", "clients/router"),
    ("pd-client", "clients/tso"),
    ("pd-client", "errs"),
    ("pd-client", "http"),
    ("pd-client", "opt"),
    ("pd-client", "pkg/retry"),
    ("pd-client", "resource_group/controller"),
    ("pd-client", "servicediscovery"),
}

RUST_LOC_RE = re.compile(r"^[a-zA-Z0-9_./-]+:\d+(,[a-zA-Z0-9_./-]+:\d+)*$")
BARE_WRITE_PATH_RE = re.compile(r"^\s*write[\s_-]*path\s*\.?\s*$", re.IGNORECASE)
PROVENANCE_MARKER_RE = re.compile(
    r"//\s*go:\s*(client-go|pd/client)\s+([A-Za-z0-9_./*]+)\s+(L[123])\b"
)

MARKER_PREFIX_TO_MODULE = {
    "client-go": "client-go",
    "pd/client": "pd-client",
}

MODULE_TO_MARKER_PREFIX = {
    "client-go": "client-go",
    "pd-client": "pd/client",
}


def expected_marker_symbol(module, pkg, sym):
    if module == "pd-client" and pkg == ".":
        pkg_leaf = "pd"
    else:
        pkg_leaf = pkg.split("/")[-1]
    return f"{pkg_leaf}.{sym}"


def scan_rust_markers(rust_root):
    """Return {(module, marker_symbol): [(rel_path, line_no, fidelity), ...]} from src/**/*.rs."""
    markers = defaultdict(list)
    src_root = os.path.join(rust_root, "src")
    if not os.path.isdir(src_root):
        return markers
    for dirpath, _, filenames in os.walk(src_root):
        for fname in sorted(filenames):
            if not fname.endswith(".rs"):
                continue
            full = os.path.join(dirpath, fname)
            rel = os.path.relpath(full, rust_root).replace(os.sep, "/")
            with open(full, encoding="utf-8", errors="replace") as f:
                for lineno, line in enumerate(f, start=1):
                    m = PROVENANCE_MARKER_RE.search(line)
                    if m:
                        mod = MARKER_PREFIX_TO_MODULE[m.group(1)]
                        markers[(mod, m.group(2))].append((rel, lineno, m.group(3)))
    return markers


def load_tsv(path):
    with open(path, encoding="utf-8") as f:
        lines = [line.rstrip("\r\n") for line in f if line.strip()]
    if not lines:
        return [], []
    cols = lines[0].split("\t")
    rows = [line.split("\t") for line in lines[1:]]
    return cols, rows


def check_tsv(path, rust_root=None):
    errors = []
    if not os.path.exists(path):
        return [f"{path}: file not found"]
    cols, raw_rows = load_tsv(path)
    if cols != HEADER:
        return [f"{path}: header mismatch: got {cols}, want {HEADER}"]
    if not raw_rows:
        return [f"{path}: no data rows"]

    seen_keys = set()
    prev_sort_key = None
    line_counts = {}
    rust_markers = scan_rust_markers(rust_root) if rust_root else None

    def rust_file_lines(rel):
        if rel not in line_counts:
            full = os.path.join(rust_root, rel)
            if not os.path.isfile(full):
                line_counts[rel] = None
            else:
                with open(full, encoding="utf-8", errors="replace") as rf:
                    line_counts[rel] = sum(1 for _ in rf)
        return line_counts[rel]

    for idx, cells in enumerate(raw_rows, start=2):
        where = f"{os.path.basename(path)}:{idx}"
        if len(cells) != len(HEADER):
            errors.append(f"{where}: expected {len(HEADER)} columns, got {len(cells)}")
            continue
        r = dict(zip(HEADER, cells))
        mod, pkg, fpath, sym, kind = r["module"], r["pkg"], r["file"], r["symbol"], r["kind"]
        if mod not in VALID_MODULES:
            errors.append(f"{where}: invalid module {mod!r}")
        if kind not in VALID_KINDS:
            errors.append(f"{where}: invalid kind {kind!r}")
        if r["called_from_tidb"] not in VALID_CALLED:
            errors.append(f"{where}: invalid called_from_tidb {r['called_from_tidb']!r}")
        try:
            sl, el, ln = int(r["start_line"]), int(r["end_line"]), int(r["lines"])
            if sl <= 0 or el < sl or ln != el - sl + 1:
                errors.append(f"{where}: invalid line span {sl}..{el} (lines={ln})")
        except ValueError:
            errors.append(f"{where}: non-integer line numbers")
            continue

        sort_key = (mod, pkg, fpath, sl, sym)
        if prev_sort_key is not None and sort_key < prev_sort_key:
            errors.append(f"{where}: not sorted ({sort_key} < {prev_sort_key})")
        prev_sort_key = sort_key

        key = (mod, fpath, sym, sl)
        if key in seen_keys:
            errors.append(f"{where}: duplicate key {key}")
        seen_keys.add(key)

        st = r["status"]
        loc, fid, imp, prio, note = r["rust_loc"], r["fidelity"], r["impact"], r["priority"], r["note"].strip()
        if st not in VALID_STATUSES:
            errors.append(f"{where}: invalid status {st!r}")
            continue

        if (mod, pkg) in AUDITED_PACKAGES and st == "todo":
            errors.append(f"{where}: audited package {mod}/{pkg} has unmapped todo row {sym}")

        if st == "mapped":
            if not loc or not RUST_LOC_RE.match(loc):
                errors.append(f"{where}: mapped row requires valid rust_loc (path:line), got {loc!r}")
            if fid not in VALID_FIDELITIES:
                errors.append(f"{where}: mapped row requires fidelity L1/L2/L3, got {fid!r}")
            if imp or prio:
                errors.append(f"{where}: mapped row must not set impact/priority ({imp!r}/{prio!r})")
            if rust_root and loc and RUST_LOC_RE.match(loc):
                for part in loc.split(","):
                    rel, lnum_s = part.rsplit(":", 1)
                    nlines = rust_file_lines(rel)
                    lnum = int(lnum_s)
                    if nlines is None:
                        errors.append(f"{where}: rust_loc file does not exist: {rel}")
                    elif lnum < 1 or lnum > nlines:
                        errors.append(f"{where}: rust_loc {part} out of range (1..{nlines})")
                marker_prefix = MODULE_TO_MARKER_PREFIX[mod]
                marker_sym = expected_marker_symbol(mod, pkg, sym)
                found = rust_markers.get((mod, marker_sym), [])
                if not found:
                    errors.append(
                        f"{where}: missing provenance marker `// go: {marker_prefix} {marker_sym} {fid}` in {rust_root}/src"
                    )
                else:
                    bad = [(rf, ln, lv) for rf, ln, lv in found if lv != fid]
                    if bad:
                        bad_s = ", ".join(f"{rf}:{ln} ({lv})" for rf, ln, lv in bad)
                        errors.append(
                            f"{where}: provenance marker fidelity mismatch for {marker_prefix} {marker_sym}: "
                            f"TSV has {fid}, Rust has {bad_s}"
                        )
        elif st == "gap":
            if loc or fid:
                errors.append(f"{where}: gap row must not set rust_loc/fidelity")
            if imp not in VALID_IMPACTS:
                errors.append(f"{where}: gap row requires impact in {sorted(VALID_IMPACTS)}, got {imp!r}")
            if prio not in VALID_PRIORITIES:
                errors.append(f"{where}: gap row requires priority P0/P1/P2, got {prio!r}")
            if not note:
                errors.append(f"{where}: gap row requires non-empty note")
        elif st == "X":
            if loc or fid or imp or prio:
                errors.append(f"{where}: X row must not set rust_loc/fidelity/impact/priority")
            if not note:
                errors.append(f"{where}: X row requires concrete exclusion note")
            elif BARE_WRITE_PATH_RE.match(note):
                errors.append(f"{where}: 'write path' alone is not a valid X reason (#598)")
        elif st == "todo":
            if loc or fid or imp or prio:
                errors.append(f"{where}: todo row must leave rust_loc/fidelity/impact/priority empty")

    return errors


def format_summary(path):
    cols, raw_rows = load_tsv(path)
    stats = defaultdict(lambda: defaultdict(int))
    for cells in raw_rows:
        r = dict(zip(cols, cells))
        key = (r["module"], r["pkg"])
        s = stats[key]
        s["total"] += 1
        if r["called_from_tidb"] == "yes":
            s["called"] += 1
        st = r["status"]
        s[st] += 1
        if st == "mapped":
            s[r["fidelity"]] += 1
        elif st == "gap":
            s[r["priority"]] += 1

    lines = [
        "| module | package | total | TiDB-called | mapped (L1/L2/L3) | gap (P0/P1/P2) | X | todo | parity (mapped/non-X) |",
        "|---|---|---:|---:|---|---:|---:|---:|---:|",
    ]
    tot = defaultdict(int)
    for (mod, pkg), s in sorted(stats.items()):
        for k, v in s.items():
            tot[k] += v
        non_x = s["total"] - s["X"]
        pct = f"{100.0 * s['mapped'] / non_x:.1f}%" if non_x else "—"
        mapped_str = f"{s['mapped']} ({s['L1']}/{s['L2']}/{s['L3']})"
        gap_str = f"{s['gap']} ({s['P0']}/{s['P1']}/{s['P2']})"
        lines.append(
            f"| {mod} | `{pkg}` | {s['total']} | {s['called']} | {mapped_str} | {gap_str} | {s['X']} | {s['todo']} | {pct} |"
        )
    non_x = tot["total"] - tot["X"]
    pct = f"{100.0 * tot['mapped'] / non_x:.1f}%" if non_x else "—"
    lines.append(
        f"| **TOTAL** | | **{tot['total']}** | **{tot['called']}** | "
        f"**{tot['mapped']} ({tot['L1']}/{tot['L2']}/{tot['L3']})** | "
        f"**{tot['gap']} ({tot['P0']}/{tot['P1']}/{tot['P2']})** | **{tot['X']}** | **{tot['todo']}** | **{pct}** |"
    )
    return "\n".join(lines)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--tsv", default=DEFAULT_TSV)
    ap.add_argument("--summary", action="store_true")
    ap.add_argument("--check-rust", help="verify rust_loc paths and line numbers against a client-rust checkout")
    args = ap.parse_args()

    errs = check_tsv(args.tsv, rust_root=args.check_rust)
    if errs:
        for e in errs[:50]:
            print(f"ERROR: {e}", file=sys.stderr)
        if len(errs) > 50:
            print(f"... and {len(errs) - 50} more errors", file=sys.stderr)
        sys.exit(1)
    if args.summary:
        print(format_summary(args.tsv))
    else:
        _, rows = load_tsv(args.tsv)
        print(f"ok: {len(rows)} rows in {args.tsv}")


if __name__ == "__main__":
    main()
