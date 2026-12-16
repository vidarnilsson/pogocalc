"""Regenerates golden_ranks.json from the original Python calculation.

Needs the old IV_Reader folder next to this one. Run from the repo root:  python3 -B testdata/gen_golden.py
Each value is a SHA-256 over 4096 little-endian uint16 ranks, ordered atk, def, sta.
"""
import hashlib, json, struct, sys
from pathlib import Path

root = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(root.parent / "IV_Reader"))
import calc_iv_ranks as calc

out = {}
for name, s in json.loads((root / "data" / "pokedex.json").read_text()).items():
    ranks = [0] * 4096
    rows = calc.rank_all_ivs((s["atk"], s["def"], s["sta"]), 1500)
    # Unlike the Python app, equal stat products are ordered by CP.
    rows.sort(key=lambda r: (r["stat_prod"], r["cp"]), reverse=True)
    for rank, r in enumerate(rows, start=1):
        ranks[r["atk_iv"] * 256 + r["def_iv"] * 16 + r["sta_iv"]] = rank
    out[name] = hashlib.sha256(struct.pack("<4096H", *ranks)).hexdigest()
(root / "testdata" / "golden_ranks.json").write_text(json.dumps(out, indent=0))
print(len(out), "tables")
