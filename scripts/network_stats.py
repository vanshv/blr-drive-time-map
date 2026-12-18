#!/usr/bin/env python3
"""Read the saved graph and report what we actually got."""
import json, math
from collections import Counter
from pathlib import Path
import osmnx as ox

DATA = Path(__file__).resolve().parent.parent / "data"

def first(v):
    if isinstance(v, (list, tuple)):
        return v[0] if v else None
    return v

def main():
    g = ox.load_graphml(DATA / "blr_drive.graphml")
    hw, spd = Counter(), Counter()
    total = 0.0
    with_speed = 0
    n = 0
    for _u, _v, d in g.edges(data=True):
        n += 1
        total += float(d.get("length") or 0)
        hw[str(first(d.get("highway")))] += 1
        s = first(d.get("speed_kph"))
        try:
            s = float(s)
        except (TypeError, ValueError):
            s = None
        if s and s > 0:
            with_speed += 1
            spd[int(round(s))] += 1
    stats = {
        "nodes": g.number_of_nodes(),
        "directed_edges": n,
        "total_km": round(total / 1000, 1),
        "edges_with_speed": with_speed,
        "speed_coverage_pct": round(100 * with_speed / n, 1),
        "top_highway_types": dict(hw.most_common(12)),
        "top_speeds_kph": dict(spd.most_common(10)),
    }
    (DATA / "network_stats.json").write_text(json.dumps(stats, indent=2))
    print(json.dumps(stats, indent=2))

if __name__ == "__main__":
    main()
