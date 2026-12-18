#!/usr/bin/env python3
"""Fit junction delay to real drive times, using road speeds measured from buses."""
import json, math, sys
from pathlib import Path
import networkx as nx, osmnx as ox
sys.path.insert(0, str(Path(__file__).resolve().parent))
import reach as R

# medians measured from 16,954 bus movements, evening peak
MEASURED = {
    "motorway": 30, "motorway_link": 22, "trunk": 20, "trunk_link": 18,
    "primary": 18, "primary_link": 16, "secondary": 19, "secondary_link": 17,
    "tertiary": 20, "tertiary_link": 17, "unclassified": 17, "residential": 17,
    "living_street": 12, "service": 13,
}
TRIPS = [
    ("Book shop -> Phoenix Whitefield", (12.9742, 77.6070), (12.9977, 77.6966), 60),
    ("Forum -> Infosys E City", (12.9348, 77.6113), (12.8503, 77.6664), 42),
    ("Orion Mall -> Airport T1", (13.0110, 77.5552), (13.1976, 77.7075), 62),
    ("Esteem Hebbal -> Prestige TP", (13.0491, 77.5934), (12.9423, 77.6936), 61),
    ("Jayanagar 4th B -> Manyata TP", (12.9266, 77.5835), (13.0483, 77.6211), 35),
]

def first(v):
    return v[0] if isinstance(v, (list, tuple)) else v

def main():
    g = R.load()
    speeds = dict(R.SPEEDS); speeds.update(MEASURED)
    for _u, _v, d in g.edges(data=True):
        kph = speeds.get(str(first(d.get("highway"))), 15)
        d["tb"] = max((d.get("length") or 0) / (kph * 1000 / 3600), 0.1)

    rows = []
    for name, a, b, real in TRIPS:
        o = ox.distance.nearest_nodes(g, X=a[1], Y=a[0]); t = ox.distance.nearest_nodes(g, X=b[1], Y=b[0])
        drive = nx.shortest_path_length(g, o, t, weight="tb")
        hops = len(nx.shortest_path(g, o, t, weight="tb")) - 1
        rows.append((name, drive, hops, real))
        print(f"{name:34s} drive {drive/60:5.1f} min  hops {hops:4d}  real {real}")

    best = None
    for j in range(0, 61):
        err = sum((math.log((drive + hops * j) / (real * 60))) ** 2 for _n, drive, hops, real in rows)
        if best is None or err < best[0]:
            best = (err, j)
    err, j = best
    print(f"\nbest junction delay: {j} s   (log error {err:.3f})")
    print(f"{'trip':34s} {'model':>6s} {'real':>5s} {'diff':>6s}")
    for name, drive, hops, real in rows:
        m = (drive + hops * j) / 60
        print(f"{name:34s} {m:6.1f} {real:5d} {m-real:+6.1f}")

if __name__ == "__main__":
    main()
