#!/usr/bin/env python3
"""Fit the two knobs to real drive times measured on Google.

Model: time = (drive time from the speed table) / k + junctions * j
k scales every road speed, j is the delay at each junction.
"""
import itertools
import math
import sys
from pathlib import Path

import networkx as nx
import osmnx as ox

sys.path.insert(0, str(Path(__file__).resolve().parent / "."))
import reach as R  # noqa: E402

TRIPS = [
    ("Book shop -> Phoenix Whitefield", (12.9742, 77.6070), (12.9977, 77.6966), 60),
    ("Forum -> Infosys E City", (12.9348, 77.6113), (12.8503, 77.6664), 42),
    ("Orion Mall -> Airport T1", (13.0110, 77.5552), (13.1976, 77.7075), 62),
    ("Esteem Hebbal -> Prestige TP", (13.0491, 77.5934), (12.9423, 77.6936), 61),
    ("Jayanagar 4th B -> Manyata TP", (12.9266, 77.5835), (13.0483, 77.6211), 35),
]


def missing(*_):
    pass


def main() -> None:
    graph = R.load()
    if "t" not in next(iter(graph.edges(data=True)))[2]:
        R.add_times(graph)
    # base drive time with every junction penalty stripped out
    for _u, _v, d in graph.edges(data=True):
        d["tb"] = max(d["t"] - R.JUNCTION_PENALTY_S, 0.1)

    rows = []
    for name, a, b, real in TRIPS:
        o = ox.distance.nearest_nodes(graph, X=a[1], Y=a[0])
        t = ox.distance.nearest_nodes(graph, X=b[1], Y=b[0])
        drive = nx.shortest_path_length(graph, o, t, weight="tb")
        hops = len(nx.shortest_path(graph, o, t, weight="tb")) - 1
        rows.append((name, drive, hops, real))
        print(f"{name:34s} drive {drive/60:5.1f} min  hops {hops:4d}  real {real:3d} min")

    best = None
    for k in [x / 100 for x in range(30, 131, 2)]:
        for j in range(0, 61, 1):
            err = 0.0
            for _n, drive, hops, real in rows:
                model = drive / k + hops * j
                err += (math.log(model / (real * 60))) ** 2
            if best is None or err < best[0]:
                best = (err, k, j)

    err, k, j = best
    print(f"\nbest fit: speed x{k:.2f}, {j} s per junction  (log error {err:.3f})")
    print(f"{'trip':34s} {'model':>6s} {'real':>5s} {'diff':>6s}")
    for name, drive, hops, real in rows:
        model = (drive / k + hops * j) / 60
        print(f"{name:34s} {model:6.1f} {real:5d} {model-real:+6.1f}")


if __name__ == "__main__":
    main()
