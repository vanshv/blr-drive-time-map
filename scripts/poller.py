#!/usr/bin/env python3
"""Poll Namma BMTC live bus positions as traffic probes.

One request per route per cycle. Positions refresh upstream about once a
minute, so a cycle of 90 s loses nothing and keeps the load modest.

Writes one gzipped JSONL file per day: data/raw/YYYY-MM-DD.jsonl.gz
"""
from __future__ import annotations

import gzip
import json
import signal
import sys
import time
from datetime import datetime, timezone, timedelta
from pathlib import Path

import requests

ROOT = Path(__file__).resolve().parent.parent
DATA = ROOT / "data"
RAW = DATA / "raw"
RAW.mkdir(parents=True, exist_ok=True)
ROUTES_FILE = DATA / "routes.json"
STOP_FILE = DATA / "poller.stop"

API = "https://bmtcmobileapi.karnataka.gov.in/WebAPI/"
HEADERS = {
    "User-Agent": (
        "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 "
        "(KHTML, like Gecko) Chrome/149.0.0.0 Safari/537.36"
    ),
    "Accept": "application/json, text/plain, */*",
    "Accept-Language": "en-US,en;q=0.9",
    "Content-Type": "application/json",
    "lan": "en",
    "deviceType": "WEB",
    "Origin": "https://nammabmtcapp.karnataka.gov.in",
    "Referer": "https://nammabmtcapp.karnataka.gov.in/",
}
IST = timezone(timedelta(hours=5, minutes=30))

# Trunk corridor routes: these cover the arterials where cars actually queue.
WANTED_ROUTES = [
    "500-D", "500-A", "500-E", "V-500D", "V-500CA",
    "335-E", "MBS-9", "K-4", "G-3", "KBS-1",
    "356", "356-M", "365", "V-365", "600",
    "201", "210", "215-B", "219", "234",
    "252", "276", "290", "300-E", "333",
    "342", "360", "375", "401", "411",
    "111", "171", "502", "507", "601",
    "D-1", "D-2", "E-1", "S-1", "10",
]

CYCLE_SECONDS = 90
REQUEST_GAP = 1.5


def log(msg: str) -> None:
    line = f"{datetime.now(IST):%Y-%m-%d %H:%M:%S} {msg}"
    print(line, flush=True)
    with open(DATA / "poller.log", "a", encoding="utf-8") as fh:
        fh.write(line + "\n")


def post(session: requests.Session, endpoint: str, body: dict) -> dict | None:
    for attempt in range(3):
        try:
            r = session.post(API + endpoint, json=body, headers=HEADERS, timeout=25)
            if r.status_code == 200:
                return r.json()
            log(f"! {endpoint} HTTP {r.status_code}")
        except (requests.RequestException, ValueError) as exc:
            log(f"! {endpoint} {type(exc).__name__}: {exc}")
        time.sleep(3 * (attempt + 1))
    return None


def resolve_routes(session: requests.Session) -> dict[int, str]:
    """Map routeid -> route number. Cached in data/routes.json."""
    if ROUTES_FILE.exists():
        return {int(k): v for k, v in json.loads(ROUTES_FILE.read_text()).items()}
    found: dict[int, str] = {}
    for name in WANTED_ROUTES:
        payload = post(session, "SearchRoute_v2", {"routetext": name})
        time.sleep(REQUEST_GAP)
        rows = (payload or {}).get("data") or []
        for row in rows:
            if not isinstance(row, dict):
                continue
            rid = row.get("routeparentid")
            rno = row.get("routeno")
            if rid and rno and rno not in found.values():
                found[int(rid)] = rno
                break
        log(f"resolve {name!r} -> {[k for k, v in found.items() if v == name] or 'none'}")
    ROUTES_FILE.write_text(json.dumps(found, indent=1))
    return found


def snapshot(session: requests.Session, rid: int, rno: str) -> list[dict]:
    payload = post(session, "SearchByRouteDetails_v4", {"routeid": rid, "servicetypeid": 0})
    if not payload:
        return []
    now = datetime.now(IST).isoformat(timespec="seconds")
    rows = []
    for direction in ("up", "down"):
        block = payload.get(direction) or {}
        for vehicle in block.get("mapData") or []:
            lat = vehicle.get("centerlat")
            lon = vehicle.get("centerlong")
            if not lat or not lon:
                continue
            rows.append({
                "fetched_at": now,
                "route_id": rid,
                "route_no": rno,
                "direction": direction,
                "vehicle_no": vehicle.get("vehiclenumber"),
                "lat": lat,
                "lon": lon,
                "heading": vehicle.get("heading"),
                "gps_time": vehicle.get("lastrefreshon"),
                "trip_pos": vehicle.get("tripposition"),
                "current_stop_id": vehicle.get("currentlocationid"),
                "next_stop_id": vehicle.get("nextlocationid"),
            })
    return rows


def today_file() -> Path:
    return RAW / f"{datetime.now(IST):%Y-%m-%d}.jsonl.gz"


def main() -> None:
    if STOP_FILE.exists():
        STOP_FILE.unlink()
    session = requests.Session()
    routes = resolve_routes(session)
    if not routes:
        log("no routes resolved, aborting")
        sys.exit(1)
    log(f"polling {len(routes)} routes every {CYCLE_SECONDS}s")

    stop = {"flag": False}

    def _stop(*_):
        stop["flag"] = True

    signal.signal(signal.SIGTERM, _stop)
    signal.signal(signal.SIGINT, _stop)

    while not stop["flag"]:
        started = time.time()
        total = 0
        with gzip.open(today_file(), "at", encoding="utf-8") as fh:
            for rid, rno in routes.items():
                rows = snapshot(session, rid, rno)
                for row in rows:
                    fh.write(json.dumps(row, separators=(",", ":")) + "\n")
                total += len(rows)
                time.sleep(REQUEST_GAP)
        log(f"cycle done: {total} vehicle pings from {len(routes)} routes")
        if STOP_FILE.exists():
            break
        time.sleep(max(0.0, CYCLE_SECONDS - (time.time() - started)))
    log("stopped")


if __name__ == "__main__":
    main()
