#!/usr/bin/env python3
"""Build the area we call Bengaluru.

Base is the real BBMP ward outline (197 wards, public Indian shapefiles map),
so the silhouette keeps the true jagged city edge. On top of it we add only
two places people expect on a Bengaluru map but BBMP leaves out: the airport
and Electronic City.

Those additions are grown from the actual road network, streamed out of the
saved GraphML one edge at a time (never loading the graph), so their edges
stay ragged like the BBMP side instead of smooth balloons.
"""
import json
import math
import xml.etree.ElementTree as ET
from pathlib import Path

import numpy as np
import pyproj
from scipy.spatial import cKDTree
from shapely.geometry import LineString, MultiPolygon, Point, Polygon, shape
from shapely.ops import transform, unary_union

ROOT = Path(__file__).resolve().parent.parent
WEB = ROOT / "web"
DATA = ROOT / "data"
GRAPH = DATA / "blr_drive.graphml"

AIRPORT = (77.7068, 13.1989)
ECITY = (77.6602, 12.8452)

# (waypoints, reach from the road in metres, destination centre, centre radius)
ZONES = [
    # Hebbal / Yelahanka side up to the airport, following the actual NH44 /
    # airport access road west of the terminal, then a wide area around it.
    ([(77.6200, 13.1000), (77.6190, 13.1500), (77.6360, 13.1760),
      (77.6750, 13.1980), AIRPORT], 3200, AIRPORT, 4200),
    # Koramangala -> Silk Board -> Electronic City (only just past the city edge).
    ([(77.6245, 12.9352), (77.6396, 12.8941), ECITY],
     2200, ECITY, 2600),
]

BBOX = (12.78, 13.27, 77.50, 77.83)  # lat_min, lat_max, lon_min, lon_max
ROAD_WIDTH = 330  # metres each side of a road

TO_M = pyproj.Transformer.from_crs(4326, 32643, always_xy=True).transform
TO_DEG = pyproj.Transformer.from_crs(32643, 4326, always_xy=True).transform


def densify(points, step=200.0):
    line = transform(TO_M, LineString(points))
    n = max(2, int(line.length / step) + 1)
    return np.array([line.interpolate(d).coords[0]
                     for d in np.linspace(0, line.length, n)])


def stream_roads():
    """Read node coords and edge endpoints from GraphML in one pass.

    Nodes are kept only inside BBOX; edge geometry tags are skipped entirely.
    """
    lat0, lat1, lon0, lon1 = BBOX
    nodes = {}
    edges = []
    for _event, elem in ET.iterparse(GRAPH, events=("end",)):
        tag = elem.tag
        if tag.endswith("node"):
            y = x = None
            for d in elem:
                k = d.get("key")
                if k == "d4":
                    y = float(d.text)
                elif k == "d5":
                    x = float(d.text)
            nid = elem.get("id")
            if x is not None and lat0 <= y <= lat1 and lon0 <= x <= lon1:
                nodes[nid] = (x, y)
            elem.clear()
        elif tag.endswith("edge"):
            a = nodes.get(elem.get("source"))
            b = nodes.get(elem.get("target"))
            if a is not None and b is not None:
                edges.append((a[0], a[1], b[0], b[1]))
            elem.clear()
    return np.array(edges)


def main() -> None:
    wards = json.loads((DATA / "blr_wards.geojson").read_text())
    base = unary_union([shape(f["geometry"]) for f in wards["features"]])
    if isinstance(base, MultiPolygon):
        base = max(base.geoms, key=lambda p: p.area)
    base_m = transform(TO_M, base)
    base_m = base_m.buffer(220).buffer(-110)

    e = stream_roads()
    print("road segments in north/east box:", len(e))
    # Project endpoints to metres once.
    x1, y1 = pyproj.Transformer.from_crs(
        4326, 32643, always_xy=True).transform(e[:, 0], e[:, 1])
    x2, y2 = pyproj.Transformer.from_crs(
        4326, 32643, always_xy=True).transform(e[:, 2], e[:, 3])
    mid = np.column_stack([(x1 + x2) / 2, (y1 + y2) / 2])

    parts = [base_m]
    for corridor, reach, centre, cradius in ZONES:
        pts = densify(corridor)
        tree = cKDTree(pts)
        dist, _ = tree.query(mid, k=1)
        cx, cy = TO_M(*centre)
        cdist = np.hypot(mid[:, 0] - cx, mid[:, 1] - cy)
        chosen = np.nonzero((dist <= reach) | (cdist <= cradius))[0]
        print(f"  zone -> {centre}: {len(chosen)} road segments")
        if len(chosen) == 0:
            continue
        # Build the ribbon in small chunks so peak memory stays low.
        acc = None
        for start in range(0, len(chosen), 800):
            idx = chosen[start:start + 800]
            chunk = [LineString([(x1[i], y1[i]), (x2[i], y2[i])]) for i in idx]
            g = unary_union(chunk).buffer(ROAD_WIDTH, quad_segs=4)
            g = g.simplify(70, preserve_topology=False)
            acc = g if acc is None else acc.union(g)
        parts.append(acc)

    merged_m = unary_union(parts)
    # Keep the main connected landmass (whatsapp-style stray road patches dropped).
    if isinstance(merged_m, MultiPolygon):
        merged_m = max(merged_m.geoms, key=lambda p: p.area)
    # Light cleanup; the ward and road-made detail stays.
    shape_m = (merged_m.buffer(300).buffer(-160)
               .simplify(90, preserve_topology=True))
    area = transform(TO_DEG, shape_m)
    if isinstance(area, MultiPolygon):
        area = max(area.geoms, key=lambda p: p.area)
    if area.interiors:
        area = Polygon(area.exterior)

    (WEB / "blr-boundary.geojson").write_text(json.dumps({
        "type": "FeatureCollection",
        "features": [{"type": "Feature", "properties": {}, "geometry": area.__geo_interface__}],
    }))

    ring = [[round(c[0], 6), round(c[1], 6)] for c in area.exterior.coords]
    world = [[70.0, 6.0], [85.0, 6.0], [85.0, 20.0], [70.0, 20.0], [70.0, 6.0]]
    (WEB / "blr-mask.geojson").write_text(json.dumps({
        "type": "FeatureCollection",
        "features": [{
            "type": "Feature",
            "properties": {},
            "geometry": {"type": "Polygon", "coordinates": [world, ring[::-1]]},
        }],
    }))

    a_m = transform(TO_M, area)
    area_km2 = a_m.area / 1e6
    perim = a_m.length / 1000
    comp = 4 * math.pi * a_m.area / (a_m.length ** 2)
    print("bounds", [round(v, 4) for v in area.bounds],
          "| ring points", len(ring), "| area km2", round(area_km2),
          "| perimeter km", round(perim, 1), "| compactness", round(comp, 3))

    checks = {
        "MG Road": (12.9757, 77.6065), "Whitefield": (12.9698, 77.7500),
        "E-City": (12.8452, 77.6602), "Airport": (13.1989, 77.7068),
        "Yelahanka": (13.1007, 77.5963), "Kengeri": (12.906, 77.482),
        "Koramangala": (12.9352, 77.6245), "Hebbal": (13.0358, 77.5946),
        "Sarjapur": (12.8600, 77.7870), "Peenya": (13.03, 77.52),
    }
    for name, (lat, lon) in checks.items():
        print(f"  {name:12s}", "inside" if area.contains(Point(lon, lat)) else "OUTSIDE")


if __name__ == "__main__":
    main()
