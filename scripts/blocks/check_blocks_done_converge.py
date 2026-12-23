#!/usr/bin/env python3
"""Ratcheted block-level converge check for every closed block in data/blocks_done.tsv.

Scans `<tidb-rs>/crates/**/*.rs` in a single pass using the same provenance syntax and
attribution rules as `tidb-rs/scripts/converge.py`:
  * `//! go-file: <path>` headers establish the Go files attributed to a Rust file;
  * `// go: [<path>] <Symbol> <level>` (with valid `L1`/`L2 (... )`/`L3`) marks a symbol ported;
  * `// go-exception: <EXC> <Symbol> ...` accounts for an exception-replaced symbol;
  * `// glue: stub of <Symbol>, blocked-by:<block> ...` accounts for a boundary stub, except a
    stub `blocked-by:<B>` for a block `B` already marked done in `data/blocks_done.tsv` is an
    error (`own_stubs`).

Every block in `data/blocks_done.tsv` must converge with 0 missing files, 0 missing functions,
and 0 own-block stubs, unless it is listed in `data/blocks_done_converge_allowlist.tsv`
(historical backfill queue tracked in tidb-rs-tracker#403).

The allowlist is a strict shrink-only ratchet:
  * A failing block not in the allowlist fails the check (new close-outs must converge).
  * An allowlisted block whose counts grow fails the check.
  * An allowlisted block whose counts shrink (or reach 0/0/0) fails the check until its
    allowlist row is lowered or removed (`--shrink`).
  * An allowlisted block not in `data/blocks_done.tsv` (or duplicated) fails the check.

Usage:
    python3 scripts/blocks/check_blocks_done_converge.py ../tidb-rs
    python3 scripts/blocks/check_blocks_done_converge.py --verbose ../tidb-rs
    python3 scripts/blocks/check_blocks_done_converge.py --shrink ../tidb-rs
"""

import argparse
import csv
import os
import re
import sys
from collections import defaultdict

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
DATA = os.path.join(ROOT, "data")

ALLOWLIST_NAME = "blocks_done_converge_allowlist.tsv"
ALLOWLIST_COLS = ["block", "missing_files", "missing_funcs", "own_stubs", "note"]

# Keep exact syntax parity with `tidb-rs/scripts/converge.py`.
FILE_RE = re.compile(r"^\s*//!\s*go-file:\s*(\S+)")
ANN_RE = re.compile(
    r"^\s*//\s*(go|go-part|go-std|go-dep|go-l3|go-exception|go-fix|glue):\s*(.*)$"
)
LEVEL_RE = re.compile(
    r"^(L1(\s+\[M-[A-Z][A-Z0-9]*(,\s*M-[A-Z][A-Z0-9]*)*\])?|L2\s+\(.+\)|L3)$"
)
STUB_RE = re.compile(r"^stub of (\S+), blocked-by:(\S+)")


def load_func_blocks(path):
    """Returns (funcs, by_block, files_by_block)."""
    funcs = {}
    by_block = defaultdict(set)
    files_by_block = defaultdict(set)
    with open(path, encoding="utf-8", newline="") as f:
        for row in csv.DictReader(f, delimiter="\t"):
            k = (row["file"], row["symbol"])
            b = row["block"]
            funcs[k] = b
            by_block[b].add(k)
            files_by_block[b].add(row["file"])
    return funcs, by_block, files_by_block


def load_blocks_done(path):
    """Returns sorted list of unique block IDs in data/blocks_done.tsv."""
    done = []
    seen = set()
    with open(path, encoding="utf-8", newline="") as f:
        for row in csv.DictReader(f, delimiter="\t"):
            b = row["block"].strip()
            if b and b not in seen:
                seen.add(b)
                done.append(b)
    return sorted(done)


def load_allowlist(path):
    """Loads allowlist rows as list of dicts and checks schema/uniqueness."""
    errors = []
    if not os.path.exists(path):
        return {}, [f"allowlist file not found: {path}"]
    with open(path, encoding="utf-8", newline="") as f:
        raw = list(csv.reader(f, delimiter="\t"))
    if not raw or raw[0] != ALLOWLIST_COLS:
        return {}, [f"{path}: header {raw[0] if raw else None} != {ALLOWLIST_COLS}"]
    entries = {}
    for line_no, r in enumerate(raw[1:], 2):
        if len(r) != len(ALLOWLIST_COLS):
            errors.append(f"{path}:{line_no}: {len(r)} fields, want {len(ALLOWLIST_COLS)}")
            continue
        block, mf_s, mfn_s, os_s, note = r
        if block in entries:
            errors.append(f"{path}:{line_no}: duplicate allowlist block {block}")
            continue
        try:
            mf, mfn, os_ = int(mf_s), int(mfn_s), int(os_s)
        except ValueError:
            errors.append(f"{path}:{line_no}: non-integer counts for {block}")
            continue
        if mf < 0 or mfn < 0 or os_ < 0 or (mf == 0 and mfn == 0 and os_ == 0):
            errors.append(
                f"{path}:{line_no}: allowlist counts for {block} must be non-negative with at least one > 0"
            )
            continue
        if not note.strip():
            errors.append(f"{path}:{line_no}: empty note for {block}")
            continue
        entries[block] = {
            "block": block,
            "missing_files": mf,
            "missing_funcs": mfn,
            "own_stubs": os_,
            "note": note,
        }
    return entries, errors


def write_allowlist(path, entries):
    rows = sorted(entries.values(), key=lambda r: r["block"])
    with open(path, "w", encoding="utf-8", newline="\n") as f:
        f.write("\t".join(ALLOWLIST_COLS) + "\n")
        for r in rows:
            f.write(
                "\t".join(
                    [
                        r["block"],
                        str(r["missing_files"]),
                        str(r["missing_funcs"]),
                        str(r["own_stubs"]),
                        r["note"],
                    ]
                )
                + "\n"
            )


def iter_rs_files(crates_dir):
    out = []
    for dirpath, dirnames, filenames in os.walk(crates_dir):
        dirnames.sort()
        for fn in sorted(filenames):
            if fn.endswith(".rs"):
                out.append(os.path.join(dirpath, fn))
    return out


def scan_tidb_rs(crates_dir, funcs):
    """Single-pass scan of crates/**/*.rs matching tidb-rs/scripts/converge.py."""
    covered_files = set()
    seen = set()
    accounted = {}

    for path in iter_rs_files(crates_dir):
        with open(path, encoding="utf-8", errors="replace") as f:
            lines = f.read().splitlines()
        go_files = [m.group(1) for line in lines if (m := FILE_RE.match(line))]
        covered_files.update(go_files)
        for line in lines:
            m = ANN_RE.match(line)
            if not m:
                continue
            kind, text = m.group(1), m.group(2).strip()
            if kind == "go":
                parts = text.split(None, 1)
                if not parts:
                    continue
                explicit_path = None
                if "/" in parts[0] and parts[0].endswith(".go"):
                    explicit_path = parts[0]
                    parts = parts[1].split(None, 1) if len(parts) > 1 else []
                    if not parts:
                        continue
                sym = parts[0]
                level = parts[1].strip() if len(parts) > 1 else "L1"
                if not LEVEL_RE.match(level):
                    continue
                candidates = [explicit_path] if explicit_path else go_files
                for gf in candidates:
                    if (gf, sym) in funcs:
                        seen.add((gf, sym))
                        break
            elif kind == "go-exception":
                parts = text.split()
                if len(parts) > 1:
                    sym = parts[1]
                    for gf in go_files:
                        if (gf, sym) in funcs:
                            accounted[(gf, sym)] = f"exception {parts[0]}"
                            break
            elif kind == "glue":
                sm = STUB_RE.match(text)
                if sm:
                    sym, blocker = sm.group(1), sm.group(2).rstrip(",")
                    for gf in go_files:
                        if (gf, sym) in funcs:
                            accounted[(gf, sym)] = f"stub {blocker}"
                            break

    return covered_files, seen, accounted


def evaluate_blocks(done_blocks, by_block, files_by_block, covered_files, seen, accounted):
    """Returns dict block -> {'missing_files': [...], 'missing_funcs': [...], 'own_stubs': [...]}."""
    results = {}
    for b in done_blocks:
        expected = by_block[b]
        not_covered = sorted(files_by_block[b] - covered_files)
        missing = sorted(
            k for k in expected if k[0] in covered_files and k not in seen and k not in accounted
        )
        own_stubs = sorted(
            k for k in expected if k not in seen and accounted.get(k) == f"stub {b}"
        )
        results[b] = {
            "missing_files": not_covered,
            "missing_funcs": missing,
            "own_stubs": own_stubs,
        }
    return results


def check_ratchet(done_blocks, results, allowlist):
    """Compares evaluated block gaps against the shrink-only allowlist.

    Returns (errors, shrunk_allowlist) where shrunk_allowlist drops clean blocks and lowers
    strictly-reduced counts for already-allowlisted blocks (never adds new blocks).
    """
    errors = []
    done_set = set(done_blocks)
    shrunk = {}

    for b in sorted(allowlist):
        if b not in done_set:
            errors.append(
                f"stale allowlist entry: {b} is not in data/blocks_done.tsv (remove it)"
            )

    for b in done_blocks:
        r = results[b]
        actual = (len(r["missing_files"]), len(r["missing_funcs"]), len(r["own_stubs"]))
        is_clean = actual == (0, 0, 0)
        entry = allowlist.get(b)
        if entry is None:
            if not is_clean:
                errors.append(
                    f"block {b} in blocks_done.tsv fails converge: "
                    f"missing_files={actual[0]}, missing_funcs={actual[1]}, own_stubs={actual[2]} "
                    f"(not allowlisted; fix //! go-file: / // go: annotations in tidb-rs)"
                )
            continue

        baseline = (entry["missing_files"], entry["missing_funcs"], entry["own_stubs"])
        if is_clean:
            errors.append(
                f"allowlisted block {b} now converges cleanly (0/0/0): "
                f"remove it from data/{ALLOWLIST_NAME} (run --shrink)"
            )
            continue

        if any(a > bl for a, bl in zip(actual, baseline)):
            errors.append(
                f"allowlisted block {b} regressed: actual={actual} > baseline={baseline}"
            )
            shrunk[b] = dict(entry)
        elif actual != baseline:
            errors.append(
                f"allowlisted block {b} improved: actual={actual} < baseline={baseline}: "
                f"lower baseline in data/{ALLOWLIST_NAME} (run --shrink)"
            )
            updated = dict(entry)
            updated["missing_files"], updated["missing_funcs"], updated["own_stubs"] = actual
            shrunk[b] = updated
        else:
            shrunk[b] = dict(entry)

    return errors, shrunk


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("tidb_rs", help="path to tidb-rs checkout (containing crates/)")
    ap.add_argument("--data-dir", default=DATA, help="path to tracker data/ directory")
    ap.add_argument(
        "--allowlist",
        default=None,
        help=f"path to allowlist TSV (default: <data-dir>/{ALLOWLIST_NAME})",
    )
    ap.add_argument(
        "--shrink",
        action="store_true",
        help="update allowlist by shrinking or removing improved/clean blocks (never adds new blocks)",
    )
    ap.add_argument(
        "--verbose",
        action="store_true",
        help="print missing files, functions, and own stubs for every non-clean block",
    )
    args = ap.parse_args(argv)

    crates_dir = os.path.join(args.tidb_rs, "crates")
    if not os.path.isdir(crates_dir):
        sys.exit(f"blocks_done_converge: crates directory not found: {crates_dir}")

    allowlist_path = args.allowlist or os.path.join(args.data_dir, ALLOWLIST_NAME)
    funcs, by_block, files_by_block = load_func_blocks(
        os.path.join(args.data_dir, "func_blocks.tsv")
    )
    done_blocks = load_blocks_done(os.path.join(args.data_dir, "blocks_done.tsv"))
    allowlist, load_errors = load_allowlist(allowlist_path)
    if load_errors:
        for e in load_errors:
            print(f"ERROR: {e}", file=sys.stderr)
        return 1

    covered_files, seen, accounted = scan_tidb_rs(crates_dir, funcs)
    results = evaluate_blocks(done_blocks, by_block, files_by_block, covered_files, seen, accounted)

    if args.verbose:
        for b in done_blocks:
            r = results[b]
            if r["missing_files"] or r["missing_funcs"] or r["own_stubs"]:
                tag = "allowlisted" if b in allowlist else "UNALLOWLISTED"
                print(
                    f"{b} [{tag}]: missing_files={len(r['missing_files'])}, "
                    f"missing_funcs={len(r['missing_funcs'])}, own_stubs={len(r['own_stubs'])}"
                )
                for f in r["missing_files"]:
                    print(f"  MISSING FILE: {f}")
                for f, s in r["missing_funcs"]:
                    print(f"  MISSING: {f} {s}")
                for f, s in r["own_stubs"]:
                    print(f"  OWN STUB: {f} {s}")

    errors, shrunk = check_ratchet(done_blocks, results, allowlist)
    if args.shrink:
        write_allowlist(allowlist_path, shrunk)
        # Re-check after shrinking: regressions or new unallowlisted blocks still fail.
        errors, _ = check_ratchet(done_blocks, results, shrunk)

    clean_count = sum(
        1
        for b in done_blocks
        if not results[b]["missing_files"]
        and not results[b]["missing_funcs"]
        and not results[b]["own_stubs"]
    )
    allow_count = len(shrunk if args.shrink else allowlist)
    if errors:
        for e in errors:
            print(f"ERROR: {e}", file=sys.stderr)
        print(
            f"blocks_done converge: FAIL ({clean_count}/{len(done_blocks)} clean, "
            f"{allow_count} allowlisted, {len(errors)} error(s))",
            file=sys.stderr,
        )
        return 1

    print(
        f"blocks_done converge ok: {clean_count}/{len(done_blocks)} clean, "
        f"{allow_count} allowlisted (ratchet)"
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
