#!/usr/bin/env python3
"""Dev server: serve the page, and answer /reach?lat=&lon=&min= with GeoJSON.

Loads the road graph once at startup, then answers clicks in ~0.1 s.
Run: .venv/bin/python scripts/server.py  [port]
"""
from __future__ import annotations

import gzip
import json
import re
import sys
import threading
import time
from collections import OrderedDict
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "scripts"))

import reach as R  # noqa: E402

CACHE: OrderedDict[str, bytes] = OrderedDict()
CACHE_SIZE = 40
MEET_CACHE: OrderedDict[str, bytes] = OrderedDict()
MEET_CACHE_SIZE = 8
LOCK = threading.Lock()
GRAPH = None


def get_graph():
    global GRAPH
    if GRAPH is None:
        GRAPH = R.load()
        if "t" not in next(iter(GRAPH.edges(data=True)))[2]:
            t0 = time.time()
            R.add_times(GRAPH)
            print(f"travel times attached in {time.time() - t0:.1f}s", flush=True)
    return GRAPH


def quantise(coord, places=4):
    return [round(coord[0], places), round(coord[1], places)]


def simplify(coords, tol=1e-4):
    """Drop points that sit on a straight line. tol is in degrees, about 11 m."""
    if len(coords) < 3:
        return [quantise(c) for c in coords]
    keep = [coords[0]]
    for c in coords[1:-1]:
        px, py = keep[-1]
        if abs(c[0] - px) > tol or abs(c[1] - py) > tol:
            keep.append(c)
    keep.append(coords[-1])
    return [quantise(c) for c in keep]


VENUES = None


def get_venues():
    """Snap every OSM venue to its nearest road junction once, then reuse."""
    global VENUES
    if VENUES is not None:
        return VENUES
    import re
    import numpy as np
    from scipy.spatial import cKDTree

    graph = get_graph()
    data = json.loads((ROOT / "data" / "places_osm.json").read_text())
    places = data["places"]
    nodes = list(graph.nodes)
    coords = np.array([[graph.nodes[n]["x"], graph.nodes[n]["y"]] for n in nodes])
    tree = cKDTree(coords)
    pts = np.array([[p["lon"], p["lat"]] for p in places])
    _, idx = tree.query(pts, k=1)
    out = []
    for p, i in zip(places, idx):
        amenity = p["amenity"]
        tags = p["tags"]
        name = p["name"]
        if amenity == "restaurant":
            is_restobar = (tags.get("bar") == "yes" or
                           re.search(r"resto\s*bar|restobar", name, re.I))
            category = "restobar" if is_restobar else "restaurant"
        elif amenity == "pub":
            category = "pub"
        else:
            category = "bar"
        cuisine = tags.get("cuisine", "").replace("_", " ").replace(";", ", ")
        cuisine = re.sub(r"\s+", " ", cuisine).strip()
        area = tags.get("addr:suburb") or tags.get("addr:street") or ""
        area = re.sub(r"\s+", " ", area).split("(")[0]
        area = ", ".join(part.strip(" ,-") for part in area.split(",") if part.strip(" ,-"))
        if len(area) > 38:
            area = area[:38].rsplit(" ", 1)[0].strip(" ,-")
        out.append({
            "name": name,
            "category": category,
            "lat": p["lat"],
            "lon": p["lon"],
            "cuisine": cuisine.strip(),
            "area": area.strip(),
            "node": nodes[int(i)],
        })
    VENUES = out
    print(f"venues ready: {len(out)}", flush=True)
    return out


def build(lat: float, lon: float, minutes: int) -> bytes:
    key = f"{lat:.4f},{lon:.4f},{minutes}"
    with LOCK:
        if key in CACHE:
            CACHE.move_to_end(key)
            return CACHE[key]
    graph = get_graph()
    node, n_nodes, n_edges, features, elapsed, snap = R.reach(graph, lat, lon, minutes)
    snap_m = round(111320 * ((snap["lat"] - lat) ** 2 +
                             ((snap["lon"] - lon) * 0.9737) ** 2) ** 0.5, 1)
    for f in features:
        f["geometry"]["coordinates"] = simplify(f["geometry"]["coordinates"])
    body = json.dumps({
        "type": "FeatureCollection",
        "features": features,
        "meta": {
            "start": [lon, lat],
            "snapped": [snap["lon"], snap["lat"]],
            "snap_m": snap_m,
            "nodes": n_nodes,
            "edges": n_edges,
            "seconds": round(elapsed, 2),
        },
    }, separators=(",", ":")).encode()
    with LOCK:
        CACHE[key] = body
        while len(CACHE) > CACHE_SIZE:
            CACHE.popitem(last=False)
    return body


def build_meet(points, minutes: int) -> bytes:
    """Intersection of reachability from 1-5 points, as gzipped-able GeoJSON."""
    key = "|".join(f"{lat:.4f},{lon:.4f}" for lat, lon in points) + f",{minutes}"
    with LOCK:
        if key in MEET_CACHE:
            MEET_CACHE.move_to_end(key)
            return MEET_CACHE[key]
    graph = get_graph()
    n_points, n_edges, features, elapsed, snaps, places = R.meet_reach(
        graph, points, minutes, get_venues())
    for f in features:
        f["geometry"]["coordinates"] = simplify(f["geometry"]["coordinates"])
    body = json.dumps({
        "type": "FeatureCollection",
        "features": features,
        "places": places,
        "meta": {
            "points": [[lon, lat] for lat, lon in points],
            "snaps": [[s["lon"], s["lat"]] for s in snaps],
            "snap_m": max(s["snap_m"] for s in snaps),
            "nodes": n_points,
            "edges": n_edges,
            "places": len(places),
            "seconds": round(elapsed, 2),
        },
    }, separators=(",", ":")).encode()
    with LOCK:
        MEET_CACHE[key] = body
        while len(MEET_CACHE) > MEET_CACHE_SIZE:
            MEET_CACHE.popitem(last=False)
    return body


def trip(f_lat, f_lon, t_lat, t_lon, speed_k, junc_s):
    import networkx as nx
    import osmnx as ox

    graph = get_graph()
    a = ox.distance.nearest_nodes(graph, X=f_lon, Y=f_lat)
    b = ox.distance.nearest_nodes(graph, X=t_lon, Y=t_lat)
    for _u, _v, d in graph.edges(data=True):
        pen = R.penalty_for(str(d.get("highway")))
        base = d["t"] - pen
        d["tw"] = (base / speed_k) + pen * (junc_s / R.SIGNAL_S)
    try:
        secs = nx.shortest_path_length(graph, a, b, weight="tw")
        km = nx.shortest_path_length(graph, a, b, weight="length") / 1000
        hops = len(nx.shortest_path(graph, a, b, weight="tw")) - 1
    except nx.NetworkXNoPath:
        return {"ok": False, "error": "no path"}
    return {"ok": True, "minutes": round(secs / 60, 1), "km": round(km, 1),
            "junctions": hops, "kmh": round(km / (secs / 3600), 1)}


class Handler(SimpleHTTPRequestHandler):
    def __init__(self, *a, **kw):
        super().__init__(*a, directory=str(ROOT), **kw)

    def log_message(self, fmt, *args):
        sys.stderr.write("%s\n" % (fmt % args))

    def do_GET(self):
        if self.path.startswith("/trip"):
            self.handle_trip()
            return
        if self.path.startswith("/reach"):
            self.handle_reach()
            return
        if self.path.startswith("/meet"):
            self.handle_meet()
            return
        super().do_GET()

    def handle_trip(self):
        """Model drive time between two points, for tuning against real times."""
        from urllib.parse import parse_qs, urlparse
        q = parse_qs(urlparse(self.path).query)
        try:
            f_lat, f_lon = float(q["flat"][0]), float(q["flon"][0])
            t_lat, t_lon = float(q["tlat"][0]), float(q["tlon"][0])
            speed_k = float(q.get("k", ["1"])[0])
            junc_s = float(q.get("j", ["4"])[0])
        except (KeyError, ValueError, IndexError):
            self.send_error(400, "need flat, flon, tlat, tlon")
            return
        body = json.dumps(trip(f_lat, f_lon, t_lat, t_lon, speed_k, junc_s)).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(body)

    def handle_meet(self):
        from urllib.parse import parse_qs, urlparse

        q = parse_qs(urlparse(self.path).query)
        raw = q.get("p", [])
        try:
            minutes = int(q.get("min", ["20"])[0])
            points = []
            for item in raw:
                lat_s, lon_s = item.split(",")
                points.append((float(lat_s), float(lon_s)))
        except (ValueError, IndexError):
            self.send_error(400, "need p=lat,lon (up to 5) and min")
            return
        if not (1 <= len(points) <= 5):
            self.send_error(400, "need between 1 and 5 points")
            return
        for lat, lon in points:
            if not (12.5 < lat < 13.4 and 77.2 < lon < 78.0):
                self.send_error(400, "outside Bengaluru")
                return
        if not (1 <= minutes <= 120):
            self.send_error(400, "bad minutes")
            return
        t0 = time.time()
        body = build_meet(points, minutes)
        sys.stderr.write(f"meet {len(points)}pt {minutes}min -> {len(body)/1e6:.1f} MB in {time.time()-t0:.2f}s\n")
        if "gzip" in (self.headers.get("Accept-Encoding") or ""):
            body = gzip.compress(body, 6)
            encoding = "gzip"
        else:
            encoding = "identity"
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Encoding", encoding)
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(body)

    def handle_reach(self):
        from urllib.parse import parse_qs, urlparse

        q = parse_qs(urlparse(self.path).query)
        try:
            lat = float(q["lat"][0])
            lon = float(q["lon"][0])
            minutes = int(q.get("min", ["20"])[0])
        except (KeyError, ValueError, IndexError):
            self.send_error(400, "need lat, lon, optional min")
            return
        if not (12.5 < lat < 13.4 and 77.2 < lon < 78.0):
            self.send_error(400, "outside Bengaluru")
            return
        t0 = time.time()
        body = build(lat, lon, minutes)
        sys.stderr.write(f"reach {lat:.4f},{lon:.4f} {minutes}min -> {len(body)/1e6:.1f} MB in {time.time()-t0:.2f}s\n")
        if "gzip" in (self.headers.get("Accept-Encoding") or ""):
            body = gzip.compress(body, 6)
            encoding = "gzip"
        else:
            encoding = "identity"
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Encoding", encoding)
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(body)


def main() -> None:
    port = int(sys.argv[1]) if len(sys.argv) > 1 else 8812
    print("loading graph ...", flush=True)
    get_graph()
    print(f"graph ready, serving on http://127.0.0.1:{port}", flush=True)
    ThreadingHTTPServer(("127.0.0.1", port), Handler).serve_forever()


if __name__ == "__main__":
    main()
