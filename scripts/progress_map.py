#!/usr/bin/env python3
"""Render a stable-shape treemap of the TiDB -> tidb-rs porting work, colored by progress.

Shape (domains -> blocks, tile area = Go-func count) is fixed by the tracker's
func_blocks.tsv, so the layout is identical every day; only the fill color (ported
fraction) changes. Run daily to watch the map "fill in".

Inputs (tidb-rs-tracker checkout):
  data/blocks.tsv        block -> domain, title, phase
  data/func_blocks.tsv   pkg, file, symbol, start_line, block   (the universe to port)
  data/blocks_done.tsv   block -> converge "n/m" or "done"      (authoritative overrides)
Input (tidb-rs checkout):
  crates/**  '// go: <Symbol>' markers = ported Go symbols

Usage: gen.py <tracker_dir> <tidb_rs_dir> <out.svg>
"""
import sys, os, re, html, datetime, collections

def load_tsv(path):
    with open(path, encoding="utf-8") as f:
        head = f.readline().rstrip("\n").split("\t")
        for line in f:
            parts = line.rstrip("\n").split("\t")
            if len(parts) < len(head):
                parts += [""] * (len(head) - len(parts))
            yield dict(zip(head, parts))

# Chinese domain label -> English (domain keys are "D0x <chinese>"; we relabel by the Dxx prefix).
DOMAIN_EN = {
    "D00": "Interfaces & context", "D01": "Base types & codec", "D02": "SQL parser",
    "D03": "Protocol & connection", "D04": "Privilege & auth", "D05": "Session & variables",
    "D06": "Meta & schema", "D07": "KV & DistSQL", "D08": "Expressions",
    "D09": "Logical optimization", "D10": "Physical opt & cost", "D11": "Statistics",
    "D12": "Executors", "D13": "Plan cache, bindings, hints", "D14": "Observability",
    "D15": "Resource control", "D16": "Rust-native optimizations", "D1": "TiFlash / MPP",
}
def domain_en(dom):
    m = re.match(r"(D\d+)", dom)
    return f"{m.group(1)} {DOMAIN_EN.get(m.group(1), '')}".strip() if m else dom

def main():
    import argparse
    ap = argparse.ArgumentParser()
    ap.add_argument("tracker"); ap.add_argument("tidb_rs"); ap.add_argument("out")
    ap.add_argument("--date", default=datetime.date.today().isoformat())
    a = ap.parse_args()
    tracker, tidb_rs, out, the_date = a.tracker, a.tidb_rs, a.out, a.date

    # block -> domain/title/phase
    binfo = {}
    for r in load_tsv(os.path.join(tracker, "data/blocks.tsv")):
        binfo[r["block"]] = (r["domain"], r["title"], r["phase"])

    # blocks that are out of scope: block id X, or phase X (non-ported write/DDL) / DEFER.
    phase = {b: binfo[b][2] for b in binfo}
    def out_of_scope(b):
        return b == "X" or phase.get(b) in ("X", "DEFER")

    # total funcs per block, and (go-file, symbol) -> block (exact; a symbol name is
    # ambiguous across blocks, so we key on the Go source file too).
    total = collections.Counter()
    fs2block = {}
    for r in load_tsv(os.path.join(tracker, "data/func_blocks.tsv")):
        b = r["block"]
        if out_of_scope(b):
            continue
        total[b] += 1
        fs2block[(r["file"], r["symbol"])] = b

    # ported (go-file, symbol) pairs from tidb-rs markers. A Rust file declares the Go
    # file(s) it maps with '//! go-file: <path>' headers; a file may declare several, so
    # a bare '// go: <Symbol> [L1|L2]' may belong to any of them. A marker may also carry
    # an explicit '<path.go> <Symbol>'. We credit (go-file, symbol) pairs that exist in
    # func_blocks, so an ambiguous bare symbol only lands on a block it really belongs to.
    ported = collections.Counter()
    seen = set()
    rx_file = re.compile(r'//!\s*go-file:\s*(\S+)')
    rx_go = re.compile(r'//\s*go:\s*(?:(\S+\.go)\s+)?([A-Za-z0-9_.]+)')
    def credit(gofile, sym):
        b = fs2block.get((gofile, sym))
        if b is not None and (gofile, sym) not in seen:
            seen.add((gofile, sym)); ported[b] += 1
    for root, _dirs, files in os.walk(os.path.join(tidb_rs, "crates")):
        if "/spike" in root.replace(os.sep, "/"):
            continue
        for fn in files:
            if not fn.endswith(".rs"):
                continue
            cur_files = []
            try:
                with open(os.path.join(root, fn), encoding="utf-8", errors="ignore") as f:
                    for line in f:
                        hm = rx_file.search(line)
                        if hm:
                            cur_files.append(hm.group(1)); continue
                        m = rx_go.search(line)
                        if m:
                            sym = m.group(2)
                            if m.group(1):
                                credit(m.group(1), sym)
                            else:
                                for gf in cur_files:
                                    credit(gf, sym)
            except OSError:
                pass

    # phase == DONE: ported before '// go:' markers existed, so markers under-count them.
    for b in total:
        if phase.get(b) == "DONE":
            ported[b] = total[b]

    # authoritative overrides from blocks_done.tsv
    for r in load_tsv(os.path.join(tracker, "data/blocks_done.tsv")):
        b, c = r["block"], r["converge"].strip()
        if b not in total:
            continue
        if c == "done":
            ported[b] = total[b]
        else:
            m = re.match(r"(\d+)\s*/\s*(\d+)", c)
            if m:
                ported[b] = max(ported[b], min(int(m.group(1)), total[b]))

    # group blocks by domain, drop X / non-port domains (out-of-scope are absent from total)
    domains = collections.defaultdict(list)
    for b, (dom, title, _ph) in binfo.items():
        if b not in total or dom.startswith("X") or dom.startswith("例外"):
            continue
        domains[dom].append(b)
    def dom_key(d):
        m = re.match(r"D(\d+)", d)
        return (0, int(m.group(1))) if m else (1, d)
    dom_order = sorted(domains, key=dom_key)

    # ---- squarified treemap helpers ----
    def squarify(items, x, y, w, h):
        # items: list of (key, area); returns list of (key, x, y, w, h)
        items = sorted(items, key=lambda t: -t[1])
        tot = sum(a for _, a in items) or 1.0
        scale = (w * h) / tot
        areas = [(k, a * scale) for k, a in items]
        out = []
        rx, ry, rw, rh = x, y, w, h
        i = 0
        while i < len(areas):
            row, j = [], i
            best = None
            while j < len(areas):
                trial = row + [areas[j]]
                short = min(rw, rh)
                s = sum(a for _, a in trial)
                side = s / short if short else s
                worst = max(max(side, (a / side) if side else 0) / (min(side, (a/side) if side else 1) or 1)
                            for _, a in trial) if trial else 1e9
                if best is None or worst <= best:
                    best, row = worst, trial
                    j += 1
                else:
                    break
            s = sum(a for _, a in row)
            if rw >= rh:
                cw = s / rh if rh else 0
                oy = ry
                for k, a in row:
                    ch = (a / cw) if cw else 0
                    out.append((k, rx, oy, cw, ch)); oy += ch
                rx += cw; rw -= cw
            else:
                ch = s / rw if rw else 0
                ox = rx
                for k, a in row:
                    cw = (a / ch) if ch else 0
                    out.append((k, ox, ry, cw, ch)); ox += cw
                ry += ch; rh -= ch
            i = j
        return out

    def color(frac):
        # grey (0) -> green (1)
        if frac <= 0: return "#2b2f36"
        g0 = (0x3a, 0x3f, 0x47); g1 = (0x3f, 0xb9, 0x50)
        c = tuple(round(g0[i] + (g1[i]-g0[i]) * frac) for i in range(3))
        return "#%02x%02x%02x" % c

    # ---- layout: domains stacked, each a squarified strip sized by its total funcs ----
    W, H = 1600, 1000
    PAD, HEAD = 10, 64
    dom_tot = {d: sum(total[b] for b in domains[d]) for d in dom_order}
    grand = sum(dom_tot.values()) or 1
    grand_ported = sum(min(ported[b], total[b]) for d in dom_order for b in domains[d])

    # pack domain rectangles with squarify at the top level too (stable, area=dom total)
    dom_rects = squarify([(d, dom_tot[d]) for d in dom_order], PAD, HEAD, W-2*PAD, H-HEAD-PAD)

    svg = []
    svg.append(f'<svg xmlns="http://www.w3.org/2000/svg" width="{W}" height="{H}" '
               f'viewBox="0 0 {W} {H}" font-family="-apple-system,Segoe UI,Roboto,sans-serif">')
    # Tile labels must not intercept pointer events, or they hide the <rect><title> tooltips.
    svg.append('<style>text{pointer-events:none}</style>')
    svg.append(f'<rect width="{W}" height="{H}" fill="#1b1e24"/>')
    pct = 100.0 * grand_ported / grand
    svg.append(f'<text x="{PAD}" y="28" fill="#e6e6e6" font-size="22" font-weight="600">'
               f'tidb-rs porting progress &#183; {html.escape(the_date)}</text>')
    svg.append(f'<text x="{PAD}" y="50" fill="#9aa4b2" font-size="14">'
               f'Grouped by domain; tile area = Go functions in the block; colour = ported fraction. '
               f'Overall {grand_ported}/{grand} ({pct:.1f}%) &#183; shape is fixed day to day, only the colour changes</text>')

    for d, dx, dy, dw, dh in dom_rects:
        blocks = domains[d]
        inner = squarify([(b, total[b]) for b in blocks], dx+2, dy+18, max(dw-4,1), max(dh-20,1))
        # domain frame + label
        svg.append(f'<rect x="{dx:.1f}" y="{dy:.1f}" width="{dw:.1f}" height="{dh:.1f}" '
                   f'fill="none" stroke="#11141a" stroke-width="2"/>')
        dpct = 100.0 * sum(min(ported[b],total[b]) for b in blocks) / (dom_tot[d] or 1)
        svg.append(f'<text x="{dx+4:.1f}" y="{dy+13:.1f}" fill="#cfd6df" font-size="12" '
                   f'font-weight="600">{html.escape(domain_en(d))} &#183; {dpct:.0f}%</text>')
        for b, bx, by, bw, bh in inner:
            frac = min(ported[b], total[b]) / (total[b] or 1)
            svg.append(f'<rect x="{bx:.1f}" y="{by:.1f}" width="{bw:.1f}" height="{bh:.1f}" '
                       f'fill="{color(frac)}" stroke="#1b1e24" stroke-width="1">'
                       f'<title>{html.escape(b)} {html.escape(binfo[b][1])}\n'
                       f'{min(ported[b],total[b])}/{total[b]} ({100*frac:.0f}%) · {binfo[b][2]}</title></rect>')
            # In-tile labels: the same facts as the hover tooltip, shown permanently
            # where they fit — block id, ported/total (pct), and the title. A dark halo
            # (paint-order stroke) keeps light text readable on both grey and green fills.
            tpct = int(round(100 * frac))
            nm = f"{min(ported[b], total[b])}/{total[b]}"
            # Keep every line inside the tile (WebKit renders widest): ~0.62*fs per ASCII
            # char, ~1em per CJK char. Drop or shorten a line rather than overflow a neighbour.
            avail = bw - 6
            lines = []
            if bw > 30 and bh > 13:
                fs1 = 10 if bw >= 38 else 9
                lines.append((b, fs1, 700))
                if bh > 27:
                    full = f"{nm} ({tpct}%)"
                    if len(full) * 8 * 0.62 <= avail:
                        lines.append((full, 8, 400))
                    else:
                        lines.append((f"{tpct}%", 8, 400))
                if bh > 42 and bw > 60:
                    title = binfo[b][1]
                    maxch = max(3, int(avail / 8.2))   # CJK chars ~ 1em at 8px
                    if len(title) > maxch:
                        title = title[:maxch - 1] + "…"
                    lines.append((title, 8, 400))
            ty = by + 12
            for txt, fs, fw in lines:
                svg.append(f'<text x="{bx+3:.1f}" y="{ty:.1f}" font-size="{fs}" '
                           f'font-weight="{fw}" fill="#ffffff" stroke="#11141a" '
                           f'stroke-width="2.2" paint-order="stroke" stroke-linejoin="round">'
                           f'{html.escape(txt)}</text>')
                ty += fs + 2
    # legend — in the top-right header strip (the tile area fills the bottom now)
    lx = W - 300
    svg.append(f'<text x="{lx}" y="46" fill="#9aa4b2" font-size="11">not started</text>')
    for i in range(11):
        f = i/10.0
        svg.append(f'<rect x="{lx+60+i*16}" y="36" width="16" height="12" fill="{color(f)}"/>')
    svg.append(f'<text x="{lx+60+11*16+6}" y="46" fill="#9aa4b2" font-size="11">done</text>')
    svg.append('</svg>')
    with open(out, "w", encoding="utf-8") as f:
        f.write("\n".join(svg))
    print(f"wrote {out}: {grand_ported}/{grand} ({pct:.1f}%), {len(dom_order)} domains, "
          f"{sum(len(v) for v in domains.values())} blocks")

if __name__ == "__main__":
    main()
