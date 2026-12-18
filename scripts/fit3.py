#!/usr/bin/env python3
"""Fit three road-speed groups plus a junction delay to real drive times.

Buses measure city streets well but crawl on expressways, so the fast roads get
their speed from the car trips themselves, not from the probes.
"""
import itertools, math, sys
from pathlib import Path
import networkx as nx, osmnx as ox
sys.path.insert(0, str(Path(__file__).resolve().parent))
import reach as R

GROUPS = {
    "fast": {"motorway", "motorway_link", "trunk", "trunk_link"},
    "arterial": {"primary", "primary_link", "secondary", "secondary_link"},
    "local": {"tertiary", "tertiary_link", "residential", "living_street",
              "unclassified", "service"},
}
TRIPS = [
    ("Bookshop -> Phoenix Whitefield", (12.9742, 77.6070), (12.9977, 77.6966), 60),
    ("Forum -> Infosys E City", (12.9348, 77.6113), (12.8503, 77.6664), 42),
    ("Orion Mall -> Airport T1", (13.0110, 77.5552), (13.1976, 77.7075), 62),
    ("Esteem Hebbal -> Prestige TP", (13.0491, 77.5934), (12.9423, 77.6936), 61),
    ("Jayanagar 4th B -> Manyata TP", (12.9266, 77.5835), (13.0483, 77.6211), 35),
]

def first(v):
    return v[0] if isinstance(v, (list, tuple)) else v

def group_of(cls):
    for name, members in GROUPS.items():
        if cls in members:
            return name
    return "local"

def main():
    g = R.load()
    # travel time per edge at the starting guess, used only to pick the route
    for _u, _v, d in g.edges(data=True):
        kph = {"fast": 55, "arterial": 26, "local": 16}[group_of(str(first(d.get("highway"))))]
        d["tb"] = max((d.get("length") or 0) / (kph * 1000 / 3600), 0.1)

    profile = []
    for name, a, b, real in TRIPS:
        o = ox.distance.nearest_nodes(g, X=a[1], Y=a[0]); t = ox.distance.nearest_nodes(g, X=b[1], Y=b[0])
        path = nx.shortest_path(g, o, t, weight="tb")
        km = {"fast": 0.0, "arterial": 0.0, "local": 0.0}
        for p, q in zip(path, path[1:]):
            e = g[p][q]
            if isinstance(next(iter(e.values())), dict):
                e = min(e.values(), key=lambda x: x["tb"])
            km[group_of(str(first(e.get("highway"))))] += (e.get("length") or 0) / 1000
        profile.append((name, km, len(path) - 1, real))

    best = None
    for fast in range(35, 76, 5):
        for art in range(16, 41, 2):
            for loc in range(10, 25, 1):
                for j in range(0, 41, 2):
                    err = 0.0
                    for _n, km, hops, real in profile:
                        model = (km["fast"] / fast * 3600 + km["arterial"] / art * 3600
                                 + km["local"] / loc * 3600 + hops * j)
                        err += (math.log(max(model, 1) / (real * 60))) ** 2
                    if best is None or err < best[0]:
                        best = (err, fast, art, loc, j)

    err, fast, art, loc, j = best
    print(f"best: fast {fast} km/h, arterial {art}, local {loc}, junction {j} s (log err {err:.3f})")
    print(f"{'trip':32s} {'model':>6s} {'real':>5s} {'diff':>6s}   km fast/art/local  hops")
    for name, km, hops, real in profile:
        model = (km["fast"] / fast * 3600 + km["arterial"] / art * 3600
                 + km["local"] / loc * 3600 + hops * j) / 60
        print(f"{name:32s} {model:6.1f} {real:5d} {model-real:+6.1f}   "
              f"{km['fast']:4.1f}/{km['arterial']:4.1f}/{km['local']:4.1f}      {hops}")

if __name__ == "__main__":
    main()
