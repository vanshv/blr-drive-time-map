#!/usr/bin/env python3
"""Turn bus pings into measured road speeds, per road class.

A bus is a traffic probe: between two pings we know how far it actually moved
and how long it took. Crude (straight-line distance, no map matching yet), but
enough to see whether the numbers are believable.
"""
import gzip
import json
import statistics
import sys
from collections import defaultdict
from datetime import datetime
from pathlib import Path

import osmnx as ox

ROOT = Path(__file__).resolve().parent.parent
DATA = ROOT / "data"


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


def haversine_m(a, b):
    dy = (b[0] - a[0]) * 111_320
    dx = (b[1] - a[1]) * 111_320 * 0.974
    return (dx * dx + dy * dy) ** 0.5


def build_lookup(graph):
    """One KD-tree over the junctions, so 20k pings do not each rebuild an index."""
    import numpy as np
    from scipy.spatial import cKDTree

    nodes = list(graph.nodes)
    coords = np.array([[graph.nodes[n]["y"], graph.nodes[n]["x"]] for n in nodes])
    tree = cKDTree(coords)
    index = {n: i for i, n in enumerate(nodes)}
    return tree, nodes, index


def edge_class_at(graph, lat, lon, lookup):
    tree, nodes, _ = lookup
    _, i = tree.query([lat, lon])
    u = nodes[int(i)]
    best = None
    for v in graph.successors(u):
        d = graph[u][v]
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


def parse(ts):
    return datetime.fromisoformat(ts)


def main():
    graph = ox.load_graphml(DATA / "blr_drive.graphml")
    lookup = build_lookup(graph)
    by_bus = load_pings()
    speeds = defaultdict(list)
    total = 0
    for bus, pings in by_bus.items():
        for a, b in zip(pings, pings[1:]):
            dt = (parse(b["fetched_at"]) - parse(a["fetched_at"])).total_seconds()
            if not (30 <= dt <= 200):
                continue
            dist = haversine_m((a["lat"], a["lon"]), (b["lat"], b["lon"]))
            if dist < 80:
                continue  # parked or stopped at a stand
            kmh = dist / dt * 3.6
            if kmh > 90:
                continue
            cls = edge_class_at(graph, (a["lat"] + b["lat"]) / 2, (a["lon"] + b["lon"]) / 2, lookup)
            if not cls:
                continue
            speeds[cls].append(kmh)
            total += 1
    print(f"usable pings: {total} from {len(by_bus)} buses\n")
    print(f"{'class':16s} {'n':>6s} {'median':>7s} {'p25':>6s} {'p75':>6s}")
    for cls, vals in sorted(speeds.items(), key=lambda kv: -len(kv[1])):
        if len(vals) < 30:
            continue
        q = statistics.quantiles(vals, n=4)
        print(f"{cls:16s} {len(vals):6d} {statistics.median(vals):7.1f} {q[0]:6.1f} {q[2]:6.1f}")


if __name__ == "__main__":
    main()
