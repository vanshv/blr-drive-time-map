#!/usr/bin/env python3
"""Turn the stored bus pings into a speed table: road class x day-of-week x hour.

This is the table the model will read instead of guessed numbers, once there is
enough history. Until then it prints how thin each bucket is.
"""
import gzip, json, statistics, sys
from collections import defaultdict
from datetime import datetime
from pathlib import Path

import osmnx as ox
from scipy.spatial import cKDTree

ROOT = Path(__file__).resolve().parent.parent
DATA = ROOT / "data"
OUT = DATA / "speeds_by_hour.json"


def load_pings():
    by_bus = defaultdict(list)
    for path in sorted((DATA / "raw").glob("*.jsonl.gz")):
        with gzip.open(path, "rt") as fh:
            for line in fh:
                try:
                    p = json.loads(line)
                except json.JSONDecodeError:
                    continue
                by_bus[p["vehicle_no"]].append(p)
    for v in by_bus.values():
        v.sort(key=lambda p: p["fetched_at"])
    return by_bus


def main():
    graph = ox.load_graphml(DATA / "blr_drive.graphml")
    nodes = list(graph.nodes)
    coords = [[graph.nodes[n]["y"], graph.nodes[n]["x"]] for n in nodes]
    tree = cKDTree(coords)

    def klass(lat, lon):
        _, i = tree.query([lat, lon])
        node = nodes[int(i)]
        best = None
        for v in graph.successors(node):
            d = graph[node][v]
            if isinstance(next(iter(d.values())), dict):
                d = min(d.values(), key=lambda x: x.get("length", 0))
            if best is None or (d.get("length") or 0) > (best.get("length") or 0):
                best = d
        if not best:
            return None
        cls = best.get("highway")
        if isinstance(cls, (list, tuple)):
            cls = cls[0] if cls else None
        return cls

    buckets = defaultdict(list)
    for _bus, pings in load_pings().items():
        for a, b in zip(pings, pings[1:]):
            t0, t1 = datetime.fromisoformat(a["fetched_at"]), datetime.fromisoformat(b["fetched_at"])
            dt = (t1 - t0).total_seconds()
            if not (30 <= dt <= 200):
                continue
            dy = (b["lat"] - a["lat"]) * 111_320
            dx = (b["lon"] - a["lon"]) * 111_320 * 0.974
            dist = (dx * dx + dy * dy) ** 0.5
            if dist < 80:
                continue
            kmh = dist / dt * 3.6
            if kmh > 90:
                continue
            cls = klass((a["lat"] + b["lat"]) / 2, (a["lon"] + b["lon"]) / 2)
            if not cls:
                continue
            weekend = "weekend" if t0.weekday() >= 5 else "weekday"
            buckets[(weekend, t0.hour, cls)].append(kmh)

    table = defaultdict(dict)
    thin = 0
    for (day, hour, cls), vals in buckets.items():
        if len(vals) < 15:
            thin += 1
            continue
        table[f"{day}|{hour:02d}"][cls] = round(statistics.median(vals), 1)

    OUT.write_text(json.dumps(table, indent=1, sort_keys=True))
    print(f"buckets written: {len(table)}   dropped as too thin: {thin}")
    print(f"saved {OUT}")
    for key in sorted(table)[:6]:
        print(" ", key, table[key])


if __name__ == "__main__":
    main()
