#!/usr/bin/env python3
"""Ratcheted block-level converge check for every closed block in data/blocks_done.tsv.

Dynamically loads `<tidb-rs>/scripts/converge.py` via `importlib` and reuses its
`load_funcs()`, `scan()`, `parse_go_annotation()`, and `STUB_RE` directly so provenance
syntax and attribution rules stay single-sourced with `tidb-rs`.

Every block in `data/blocks_done.tsv` must converge with 0 missing files, 0 missing functions,
and 0 own-block stubs, unless it is listed in `data/blocks_done_converge_allowlist.tsv`
(historical backfill queue tracked in tidb-rs-tracker#403).

The allowlist is a strict shrink-only ratchet:
  * A failing block not in the allowlist fails the check (new close-outs must converge).
  * An allowlisted block whose counts grow (`actual > baseline`) fails the check.
  * When `--base-allowlist` or `--base-ref` is supplied (as in PR CI), adding a new block to
    the allowlist or raising any count above the base allowlist fails the check unless
    `--allow-expand` is explicitly passed.
  * When an allowlisted block improves (`actual < baseline`) or reaches `0/0/0`, a warning is
    emitted (exit 0) so fixing gaps in `tidb-rs` never blocks unrelated tracker PRs; run
    `--shrink` to lower or remove its row.
  * An allowlisted block not in `data/blocks_done.tsv` (or duplicated) fails the check.

Usage:
    python3 scripts/blocks/check_blocks_done_converge.py ../tidb-rs
    python3 scripts/blocks/check_blocks_done_converge.py --base-ref FETCH_HEAD ../tidb-rs
    python3 scripts/blocks/check_blocks_done_converge.py --verbose ../tidb-rs
    python3 scripts/blocks/check_blocks_done_converge.py --shrink ../tidb-rs
"""

import argparse
import csv
import importlib.util
import io
import os
import subprocess
import sys
from collections import defaultdict

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
DATA = os.path.join(ROOT, "data")

ALLOWLIST_NAME = "blocks_done_converge_allowlist.tsv"
ALLOWLIST_REL_GIT_PATH = f"data/{ALLOWLIST_NAME}"
ALLOWLIST_COLS = ["block", "missing_files", "missing_funcs", "own_stubs", "note"]


def load_converge_module(tidb_rs_dir):
    """Loads `<tidb-rs>/scripts/converge.py` via importlib."""
    script_path = os.path.join(tidb_rs_dir, "scripts", "converge.py")
    if not os.path.isfile(script_path):
        sys.exit(f"blocks_done_converge: converge script not found: {script_path}")
    spec = importlib.util.spec_from_file_location("tidb_rs_converge", script_path)
    if spec is None or spec.loader is None:
        sys.exit(f"blocks_done_converge: failed to create module spec for {script_path}")
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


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


def parse_allowlist_text(text, label):
    """Parses allowlist TSV text into (entries_dict, errors_list)."""
    errors = []
    raw = list(csv.reader(io.StringIO(text), delimiter="\t"))
    if not raw or raw[0] != ALLOWLIST_COLS:
        return {}, [f"{label}: header {raw[0] if raw else None} != {ALLOWLIST_COLS}"]
    entries = {}
    for line_no, r in enumerate(raw[1:], 2):
        if len(r) != len(ALLOWLIST_COLS):
            errors.append(f"{label}:{line_no}: {len(r)} fields, want {len(ALLOWLIST_COLS)}")
            continue
        block, mf_s, mfn_s, os_s, note = r
        if block in entries:
            errors.append(f"{label}:{line_no}: duplicate allowlist block {block}")
            continue
        try:
            mf, mfn, os_ = int(mf_s), int(mfn_s), int(os_s)
        except ValueError:
            errors.append(f"{label}:{line_no}: non-integer counts for {block}")
            continue
        if mf < 0 or mfn < 0 or os_ < 0 or (mf == 0 and mfn == 0 and os_ == 0):
            errors.append(
                f"{label}:{line_no}: allowlist counts for {block} must be non-negative with at least one > 0"
            )
            continue
        if not note.strip():
            errors.append(f"{label}:{line_no}: empty note for {block}")
            continue
        entries[block] = {
            "block": block,
            "missing_files": mf,
            "missing_funcs": mfn,
            "own_stubs": os_,
            "note": note,
        }
    return entries, errors


def load_allowlist(path):
    """Loads allowlist rows from disk and checks schema/uniqueness."""
    if not os.path.exists(path):
        return {}, [f"allowlist file not found: {path}"]
    with open(path, encoding="utf-8", newline="") as f:
        return parse_allowlist_text(f.read(), path)


def load_allowlist_from_git(ref, repo_root=ROOT, rel_path=ALLOWLIST_REL_GIT_PATH):
    """Loads allowlist from a git ref.

    Returns (entries_or_None, errors):
      * `(None, [])` only when `ref` is a valid commit that does not yet contain `rel_path`
        (initial bootstrap PR introducing the allowlist).
      * `(None, [err])` if `ref` is invalid or git fails.
      * `(entries, errs)` otherwise.
    """
    verify = subprocess.run(
        ["git", "-C", repo_root, "rev-parse", "--verify", f"{ref}^{{commit}}"],
        capture_output=True,
        text=True,
    )
    if verify.returncode != 0:
        return None, [f"invalid --base-ref {ref!r}: {verify.stderr.strip()}"]
    exists = subprocess.run(
        ["git", "-C", repo_root, "cat-file", "-e", f"{ref}:{rel_path}"],
        capture_output=True,
        text=True,
    )
    if exists.returncode != 0:
        return None, []
    show = subprocess.run(
        ["git", "-C", repo_root, "show", f"{ref}:{rel_path}"],
        capture_output=True,
        text=True,
    )
    if show.returncode != 0:
        return None, [f"git show {ref}:{rel_path} failed: {show.stderr.strip()}"]
    return parse_allowlist_text(show.stdout, f"{ref}:{rel_path}")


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


def scan_tidb_rs(crates_dir, funcs, converge):
    """Single-pass scan of crates/**/*.rs reusing tidb-rs/scripts/converge.py."""
    covered_files = set()
    seen = set()
    accounted = {}

    for path in iter_rs_files(crates_dir):
        go_files, anns, _, _ = converge.scan(path, funcs)
        covered_files.update(go_files)
        for _, kind, text in anns:
            if kind == "go":
                f, sym, _, err = converge.parse_go_annotation(text, go_files, funcs)
                if err is None and f is not None and sym is not None:
                    seen.add((f, sym))
            elif kind == "go-exception":
                parts = text.split()
                if len(parts) > 1:
                    sym = parts[1]
                    for gf in go_files:
                        if (gf, sym) in funcs:
                            accounted[(gf, sym)] = f"exception {parts[0]}"
                            break
            elif kind == "glue":
                sm = converge.STUB_RE.match(text)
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


def check_base_monotonicity(allowlist, base_allowlist):
    """Checks that `allowlist` neither adds blocks nor increases counts vs `base_allowlist`."""
    errors = []
    for b, entry in sorted(allowlist.items()):
        cur = (entry["missing_files"], entry["missing_funcs"], entry["own_stubs"])
        base_entry = base_allowlist.get(b)
        if base_entry is None:
            errors.append(
                f"allowlist expansion blocked: {b} ({cur}) is not in base allowlist "
                f"(pass --allow-expand only with explicit approval)"
            )
            continue
        base = (
            base_entry["missing_files"],
            base_entry["missing_funcs"],
            base_entry["own_stubs"],
        )
        if any(c > bl for c, bl in zip(cur, base)):
            errors.append(
                f"allowlist expansion blocked: {b} baseline grew from {base} to {cur} "
                f"(pass --allow-expand only with explicit approval)"
            )
    return errors


def check_ratchet(done_blocks, results, allowlist, base_allowlist=None, allow_expand=False):
    """Compares evaluated block gaps against the allowlist (and optional base allowlist).

    Returns (errors, warnings, shrunk_allowlist):
      * `errors` block CI (unallowlisted gaps, regressions, stale entries, or base expansion).
      * `warnings` are non-fatal notices when an allowlisted block improves or reaches 0/0/0.
      * `shrunk_allowlist` drops clean blocks and lowers improved counts (never adds blocks).
    """
    errors = []
    warnings = []
    done_set = set(done_blocks)
    shrunk = {}

    if base_allowlist is not None and not allow_expand:
        errors.extend(check_base_monotonicity(allowlist, base_allowlist))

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
            warnings.append(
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
            warnings.append(
                f"allowlisted block {b} improved: actual={actual} < baseline={baseline}: "
                f"lower baseline in data/{ALLOWLIST_NAME} (run --shrink)"
            )
            updated = dict(entry)
            updated["missing_files"], updated["missing_funcs"], updated["own_stubs"] = actual
            shrunk[b] = updated
        else:
            shrunk[b] = dict(entry)

    return errors, warnings, shrunk


def main(argv=None):
    ap = argparse.ArgumentParser(
        description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter
    )
    ap.add_argument("tidb_rs", help="path to tidb-rs checkout (containing crates/ and scripts/converge.py)")
    ap.add_argument("--data-dir", default=DATA, help="path to tracker data/ directory")
    ap.add_argument(
        "--allowlist",
        default=None,
        help=f"path to allowlist TSV (default: <data-dir>/{ALLOWLIST_NAME})",
    )
    ap.add_argument(
        "--base-allowlist",
        default=None,
        help="path to base-branch allowlist TSV to forbid allowlist expansion",
    )
    ap.add_argument(
        "--base-ref",
        default=None,
        help="git ref in this repo from which to load the base allowlist (for PR CI)",
    )
    ap.add_argument(
        "--allow-expand",
        action="store_true",
        help="explicit override allowing new allowlist blocks or higher baselines vs base",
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

    if args.base_allowlist and args.base_ref:
        sys.exit("blocks_done_converge: specify at most one of --base-allowlist and --base-ref")

    crates_dir = os.path.join(args.tidb_rs, "crates")
    if not os.path.isdir(crates_dir):
        sys.exit(f"blocks_done_converge: crates directory not found: {crates_dir}")

    converge = load_converge_module(args.tidb_rs)
    funcs = converge.load_funcs(os.path.join(args.data_dir, "func_blocks.tsv"))
    by_block = defaultdict(set)
    files_by_block = defaultdict(set)
    for (f, sym), (blk, _) in funcs.items():
        by_block[blk].add((f, sym))
        files_by_block[blk].add(f)

    allowlist_path = args.allowlist or os.path.join(args.data_dir, ALLOWLIST_NAME)
    done_blocks = load_blocks_done(os.path.join(args.data_dir, "blocks_done.tsv"))
    allowlist, load_errors = load_allowlist(allowlist_path)
    if load_errors:
        for e in load_errors:
            print(f"ERROR: {e}", file=sys.stderr)
        return 1

    base_allowlist = None
    if args.base_allowlist:
        base_allowlist, base_errors = load_allowlist(args.base_allowlist)
        if base_errors:
            for e in base_errors:
                print(f"ERROR: {e}", file=sys.stderr)
            return 1
    elif args.base_ref:
        base_allowlist, base_errors = load_allowlist_from_git(args.base_ref)
        if base_errors:
            for e in base_errors:
                print(f"ERROR: {e}", file=sys.stderr)
            return 1
        if base_allowlist is None:
            print(
                f"info: {ALLOWLIST_REL_GIT_PATH} does not exist on base ref {args.base_ref}; "
                f"skipping base monotonicity check",
                file=sys.stderr,
            )

    covered_files, seen, accounted = scan_tidb_rs(crates_dir, funcs, converge)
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

    errors, warnings, shrunk = check_ratchet(
        done_blocks,
        results,
        allowlist,
        base_allowlist=base_allowlist,
        allow_expand=args.allow_expand,
    )
    if args.shrink:
        write_allowlist(allowlist_path, shrunk)
        errors, warnings, _ = check_ratchet(
            done_blocks,
            results,
            shrunk,
            base_allowlist=base_allowlist,
            allow_expand=args.allow_expand,
        )

    for w in warnings:
        print(f"WARNING: {w}", file=sys.stderr)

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

    warn_suffix = f", {len(warnings)} warning(s)" if warnings else ""
    print(
        f"blocks_done converge ok: {clean_count}/{len(done_blocks)} clean, "
        f"{allow_count} allowlisted (ratchet{warn_suffix})"
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
