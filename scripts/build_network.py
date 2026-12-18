#!/usr/bin/env python3
"""Step 2: pull the Bengaluru car road network from OpenStreetMap.

Saves data/blr_drive.graphml and prints what we got: how many road segments,
how much length, and how many carry a speed tag.
"""
from __future__ import annotations

import json
from collections import Counter
from pathlib import Path

import osmnx as ox

ROOT = Path(__file__).resolve().parent.parent
DATA = ROOT / "data"
DATA.mkdir(exist_ok=True)

# west, south, east, north — Bengaluru core plus the tech corridors.
BBOX = (77.36, 12.70, 77.88, 13.38)


def main() -> None:
    ox.settings.use_cache = True
    ox.settings.cache_folder = str(DATA / "osmnx_cache")
    ox.settings.log_console = True
    ox.settings.requests_timeout = 300

    print(f"fetching drive network for bbox {BBOX} ...")
    graph = ox.graph_from_bbox(BBOX, network_type="drive", simplify=True)
    graph = ox.routing.add_edge_speeds(graph)
    graph = ox.routing.add_edge_travel_times(graph)
    ox.save_graphml(graph, DATA / "blr_drive.graphml")

    edges = graph.edges(data=True)
    highways = Counter()
    speeds = Counter()
    total_len = 0.0
    with_speed = 0
    n = 0
    for _u, _v, data in edges:
        n += 1
        length = data.get("length") or 0.0
        total_len += length
        highways[data.get("highway")] += 1
        speed = data.get("speed_kph")
        if speed:
            with_speed += 1
            speeds[int(round(speed))] += 1

    stats = {
        "nodes": graph.number_of_nodes(),
        "edges": n,
        "total_km": round(total_len / 1000, 1),
        "edges_with_speed": with_speed,
        "speed_coverage_pct": round(100 * with_speed / max(n, 1), 1),
        "highway_types": dict(highways.most_common(15)),
        "top_speeds_kph": dict(speeds.most_common(10)),
    }
    (DATA / "network_stats.json").write_text(json.dumps(stats, indent=2))
    print(json.dumps(stats, indent=2))


if __name__ == "__main__":
    main()
