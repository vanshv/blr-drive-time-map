#!/usr/bin/env python3
"""Assert every preset start point actually lands on the road network.

Catches the classic bug: a point outside the downloaded map area snaps to the
nearest edge of the map and draws a picture that starts kilometres away.

Run with the dev server up:  .venv/bin/python scripts/check_presets.py
"""
import json
import sys
from pathlib import Path

import requests

PRESETS = {
    "MG_Road": (12.9757, 77.6065),
    "Whitefield": (12.9698, 77.7500),
    "Electronic_City": (12.8452, 77.6602),
    "Airport": (13.1989, 77.7068),
    "Koramangala": (12.9352, 77.6245),
    "Hebbal": (13.0358, 77.5913),
    "Yeshwanthpur": (13.0280, 77.5540),
}
MAX_SNAP_M = 400
URL = sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:8812/reach"

fail = 0
for name, (lat, lon) in PRESETS.items():
    r = requests.get(URL, params={"lat": lat, "lon": lon, "min": 20}, timeout=120)
    if r.status_code != 200:
        print(f"FAIL {name}: HTTP {r.status_code} {r.text[:100]}")
        fail += 1
        continue
    meta = r.json()["meta"]
    ok = meta["snap_m"] <= MAX_SNAP_M and meta["edges"] > 0
    print(f"{'ok  ' if ok else 'FAIL'} {name}: snapped {meta['snap_m']} m, "
          f"{meta['edges']:,} segments, {meta['seconds']} s search")
    fail += 0 if ok else 1
sys.exit(1 if fail else 0)
