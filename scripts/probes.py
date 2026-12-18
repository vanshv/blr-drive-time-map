#!/usr/bin/env python3
"""Read the stored BMTC bus pings, including partially corrupted daily files.

The poller appends one gzip member per poll cycle. If the machine dies mid-write
the file ends with a truncated member; some older files also contain a corrupt
member in the middle. Plain gzip.open() gives up at the first bad byte, so this
module walks the members, keeps every member that decompresses cleanly and
reports what it had to skip.

Public API:
    load_pings()  -> (by_vehicle, stats)
    pings_paths() -> sorted list of raw *.jsonl.gz files
"""
from __future__ import annotations

import json
import zlib
from collections import defaultdict
from datetime import datetime
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
RAW = ROOT / "data" / "raw"
GZIP_MAGIC = b"\x1f\x8b\x08"


def _dedupe_key(r: dict) -> tuple:
    return (
        r.get("fetched_at"), r.get("route_no"), r.get("direction"),
        r.get("vehicle_no"), r.get("lat"), r.get("lon"), r.get("gps_time"),
    )


def read_gz_members(path: Path):
    """Yield (member_index, parsed_rows, skipped_bytes_before) per valid member."""
    raw = path.read_bytes()
    pos = 0
    member = 0
    skipped = 0
    n = len(raw)
    while pos < n:
        i = raw.find(GZIP_MAGIC, pos)
        if i < 0:
            skipped += n - pos
            break
        skipped += i - pos
        try:
            d = zlib.decompressobj(16 + zlib.MAX_WBITS)
            out = d.decompress(raw[i:]) + d.flush()
            if not d.eof:
                raise zlib.error("member has no end-of-stream")
            rows = []
            for line in out.split(b"\n"):
                if not line.strip():
                    continue
                try:
                    rows.append(json.loads(line))
                except (json.JSONDecodeError, UnicodeDecodeError):
                    continue
            yield member, rows, skipped, i
            member += 1
            skipped = 0
            pos = n - len(d.unused_data)
        except zlib.error:
            # Not a real member start (could be the magic bytes inside a
            # corrupt region). Skip one byte and look for the next member.
            skipped += 1
            pos = i + 1


def load_pings(raw_dir: Path = RAW):
    """Return (by_vehicle, stats).

    by_vehicle: {vehicle_no: [ping, ...]} sorted by fetched_at, de-duplicated.
    stats: per-file counts of rows kept, unique pings, skipped bytes, time span.
    """
    by_vehicle = defaultdict(list)
    stats = []
    seen = set()
    for path in sorted(Path(raw_dir).glob("*.jsonl.gz")):
        rows = 0
        uniq = 0
        skipped = 0
        members = 0
        first = last = None
        for member, parsed, skipped_before, offset in read_gz_members(path):
            members += 1
            skipped += skipped_before
            for r in parsed:
                if "vehicle_no" not in r or "lat" not in r or "lon" not in r:
                    continue
                rows += 1
                key = _dedupe_key(r)
                if key in seen:
                    continue
                seen.add(key)
                uniq += 1
                by_vehicle[r["vehicle_no"]].append(r)
                t = r.get("fetched_at")
                if t:
                    if first is None or t < first:
                        first = t
                    if last is None or t > last:
                        last = t
        stats.append({
            "file": path.name, "members": members, "rows": rows, "unique": uniq,
            "skipped_bytes": skipped, "first": first, "last": last,
        })
    for pings in by_vehicle.values():
        pings.sort(key=lambda r: r.get("fetched_at") or "")
    return by_vehicle, stats


def parse_ts(ts: str) -> datetime:
    return datetime.fromisoformat(ts)


def main() -> None:
    by_vehicle, stats = load_pings()
    total_unique = sum(s["unique"] for s in stats)
    for s in stats:
        print(f"{s['file']}  members={s['members']:3d}  rows={s['rows']:7,d}  "
              f"unique={s['unique']:7,d}  skipped_bytes={s['skipped_bytes']:6,d}  "
              f"{s['first']} .. {s['last']}")
    print(f"TOTAL unique={total_unique:,}  vehicles={len(by_vehicle)}")


if __name__ == "__main__":
    main()
