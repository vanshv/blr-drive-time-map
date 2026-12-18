#!/usr/bin/env python3
"""Step 3: prototype. From a start point, which roads are inside N minutes?

Loads the saved network, gives every edge a travel time from a speed table,
runs one shortest-path search outward, and writes the reached roads as GeoJSON
with a `min` band per road.

Usage:
    python scripts/reach.py MG_Road Whitefield Electronic_City
"""
from __future__ import annotations

import json
import pickle
import sys
import time
from pathlib import Path

import networkx as nx
import osmnx as ox

ROOT = Path(__file__).resolve().parent.parent
DATA = ROOT / "data"
PKL = DATA / "blr_drive.pkl"
OUT = DATA / "reach"
OUT.mkdir(exist_ok=True)

# Plain km/h per road type. First guess, tuned later against real trips.
SPEEDS = {
    # Fitted to five car trips read off Google at about 7:30 pm on a Friday,
    # with city speeds sanity-checked against bus GPS. Fast roads come from the
    # car trips, not the buses: buses crawl on expressways and would drag them down.
    "motorway": 60, "motorway_link": 45,
    "trunk": 45, "trunk_link": 40,
    "primary": 36, "primary_link": 30,
    "secondary": 30, "secondary_link": 26,
    "tertiary": 22, "tertiary_link": 18,
    "unclassified": 16, "residential": 12,
    "living_street": 10, "service": 12,
}
DEFAULT_SPEED = 12
MINOR = {"residential", "living_street", "service", "unclassified"}
# Seconds lost at a junction. Big difference by road type: a junction on a main
# road is usually signalised and costs real time, a side-street corner does not.
ARTERIAL = {"motorway", "motorway_link", "trunk", "trunk_link",
            "primary", "primary_link", "secondary", "secondary_link"}
SIGNAL_S = 20.0
CORNER_S = 2.0
JUNCTION_PENALTY_S = SIGNAL_S  # kept for older call sites

POINTS = {
    "MG_Road": (12.9757, 77.6065),
    "Whitefield": (12.9698, 77.7500),
    "Electronic_City": (12.8452, 77.6602),
}


def first(v):
    return v[0] if isinstance(v, (list, tuple)) else v


KEEP_EDGE = {"length", "highway", "t", "geometry", "tb", "tw", "speed_kph"}
KEEP_NODE = {"x", "y", "street_count"}


def prune(graph):
    """osmnx carts around every tag it found. We need four of them.
    Dropping the rest roughly halves the memory the graph holds."""
    for _n, d in graph.nodes(data=True):
        for k in list(d):
            if k not in KEEP_NODE:
                del d[k]
    for _u, _v, d in graph.edges(data=True):
        for k in list(d):
            if k not in KEEP_EDGE:
                del d[k]
        geom = d.get("geometry")
        if geom is not None and not isinstance(geom, list):
            # A shapely LineString costs far more than the numbers inside it.
            d["geometry"] = [(round(x, 6), round(y, 6)) for x, y in geom.coords]
            d["geom"] = "list"
    return graph


def load():
    if PKL.exists():
        with open(PKL, "rb") as fh:
            return prune(pickle.load(fh))
    print("loading graphml (slow, once) ...", flush=True)
    graph = ox.load_graphml(DATA / "blr_drive.graphml")
    prune(graph)
    with open(PKL, "wb") as fh:
        pickle.dump(graph, fh, protocol=5)
    del graph
    release_memory()
    return load()


def release_memory():
    """Hand the build-time peak back to the OS. Without this the process sits on
    several gigabytes of freed-but-not-returned pages."""
    import ctypes
    import gc
    gc.collect()
    try:
        ctypes.CDLL("libc.so.6").malloc_trim(0)
    except (OSError, AttributeError):
        pass


def penalty_for(cls: str) -> float:
    return SIGNAL_S if cls in ARTERIAL else CORNER_S


def add_times(graph) -> None:
    for _u, _v, d in graph.edges(data=True):
        cls = str(first(d.get("highway")))
        kph = SPEEDS.get(cls, DEFAULT_SPEED)
        metres = float(d.get("length") or 0.0)
        d["t"] = metres / (kph * 1000 / 3600) + penalty_for(cls)


def reach(graph, lat, lon, minutes):
    node = ox.distance.nearest_nodes(graph, X=lon, Y=lat)
    start = time.time()
    dist = nx.single_source_dijkstra_path_length(graph, node, cutoff=minutes * 60, weight="t")
    elapsed = time.time() - start
    reached = 0
    features = []
    seen = set()
    # At longer cutoffs the picture is a city-wide view, so hair-length segments
    # are invisible anyway. Dropping them is most of the memory saving.
    min_len = 15 if minutes <= 20 else 25 if minutes <= 30 else 45
    for u, v, d in graph.edges(data=True):
        if u in dist and v in dist:
            if (d.get("length") or 0) < min_len:
                continue
            key = (u, v) if u < v else (v, u)
            if key in seen:
                continue
            seen.add(key)
            reached += 1
            band = int(max(dist[u], dist[v]) // 60)
            geom = d.get("geometry")
            if geom is None:
                a, b = graph.nodes[u], graph.nodes[v]
                coords = [[a["x"], a["y"]], [b["x"], b["y"]]]
            else:
                coords = geom
            cls = str(first(d.get("highway")))
            features.append({
                "type": "Feature",
                "properties": {
                    "min": band,
                    "kmh": round(SPEEDS.get(cls, DEFAULT_SPEED)),
                    "minor": 1 if cls in MINOR else 0,
                    "cls": cls,
                },
                "geometry": {"type": "LineString", "coordinates": coords},
            })
    snap = {
        "node": int(node),
        "lat": graph.nodes[node]["y"],
        "lon": graph.nodes[node]["x"],
    }
    return node, len(dist), reached, features, elapsed, snap


def meet_reach(graph, points, minutes, venues=None):
    """Roads reachable within `minutes` from every point (the intersection).

    Band per road = the slowest of the friends' travel times to it.
    """
    start = time.time()
    dists = []
    snaps = []
    for lat, lon in points:
        node = ox.distance.nearest_nodes(graph, X=lon, Y=lat)
        dist = nx.single_source_dijkstra_path_length(graph, node, cutoff=minutes * 60, weight="t")
        dists.append(dist)
        snaps.append({
            "node": int(node),
            "lat": graph.nodes[node]["y"],
            "lon": graph.nodes[node]["x"],
            "snap_m": round(111320 * ((graph.nodes[node]["y"] - lat) ** 2 +
                                      ((graph.nodes[node]["x"] - lon) * 0.9737) ** 2) ** 0.5, 1),
        })
    elapsed = time.time() - start
    reached = 0
    features = []
    seen = set()
    min_len = 15 if minutes <= 20 else 25 if minutes <= 30 else 45
    for u, v, d in graph.edges(data=True):
        worst = 0.0
        ok = True
        for dist in dists:
            du = dist.get(u)
            dv = dist.get(v)
            if du is None or dv is None:
                ok = False
                break
            m = du if du > dv else dv
            if m > worst:
                worst = m
        if not ok:
            continue
        if (d.get("length") or 0) < min_len:
            continue
        key = (u, v) if u < v else (v, u)
        if key in seen:
            continue
        seen.add(key)
        reached += 1
        band = int(worst // 60)
        geom = d.get("geometry")
        if geom is None:
            a, b = graph.nodes[u], graph.nodes[v]
            coords = [[a["x"], a["y"]], [b["x"], b["y"]]]
        else:
            coords = geom
        cls = str(first(d.get("highway")))
        features.append({
            "type": "Feature",
            "properties": {
                "min": band,
                "kmh": round(SPEEDS.get(cls, DEFAULT_SPEED)),
                "minor": 1 if cls in MINOR else 0,
                "cls": cls,
            },
            "geometry": {"type": "LineString", "coordinates": coords},
        })
    place_rows = []
    if venues:
        for v in venues:
            node = v["node"]
            worst = 0.0
            ok = True
            for dist in dists:
                dv = dist.get(node)
                if dv is None:
                    ok = False
                    break
                if dv > worst:
                    worst = dv
            if ok:
                place_rows.append((worst, v))
        place_rows.sort(key=lambda row: (row[0], row[1]["name"].lower()))
    places_out = [{
        "name": v["name"],
        "category": v["category"],
        "lat": v["lat"],
        "lon": v["lon"],
        "min": max(1, int(round(worst / 60))),
        "cuisine": v["cuisine"],
        "area": v["area"],
    } for worst, v in place_rows]
    return len(dists), reached, features, elapsed, snaps, places_out


def main() -> None:
    graph = load()
    if "t" not in next(iter(graph.edges(data=True)))[2]:
        add_times(graph)
    names = sys.argv[1:] or ["MG_Road"]
    for name in names:
        if name not in POINTS:
            print(f"unknown point {name}; choose from {list(POINTS)}")
            continue
        lat, lon = POINTS[name]
        for minutes in (20,):
            node, n_nodes, n_edges, features, elapsed, snap = reach(graph, lat, lon, minutes)
            path = OUT / f"{name}_{minutes}min.geojson"
            path.write_text(json.dumps({"type": "FeatureCollection", "features": features}))
            print(f"{name}: {minutes} min -> {n_nodes} junctions, {n_edges} road segments, "
                  f"{path.stat().st_size/1e6:.1f} MB, search {elapsed:.1f}s")


if __name__ == "__main__":
    main()
