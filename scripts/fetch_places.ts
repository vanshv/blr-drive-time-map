// Pull restaurants, bars, pubs and beer gardens around Bengaluru from the
// public OpenStreetMap Overpass API and save a compact JSON file.
//
// Run: node scripts/fetch_places.ts
// No dependencies; Node 24 runs TypeScript directly.

import { writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import path from "node:path";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const OUT = path.join(ROOT, "data", "places_osm.json");

// Padded box around the drawn city boundary.
const BBOX = { south: 12.78, west: 77.42, north: 13.27, east: 77.82 };

const QUERY = `[out:json][timeout:120];
(
  nwr["amenity"~"^(restaurant|bar|pub|biergarten)$"](${BBOX.south},${BBOX.west},${BBOX.north},${BBOX.east});
);
out center tags;`;

const KEEP_TAGS = [
  "amenity", "name", "cuisine", "opening_hours", "website", "phone",
  "contact:phone", "contact:website", "addr:street", "addr:suburb",
  "addr:city", "addr:housenumber", "outdoor_seating", "bar", "brewery",
  "microbrewery", "takeaway", "delivery", "wheelchair", "smoking",
] as const;

type OsmElement = {
  type: string;
  id: number;
  lat?: number;
  lon?: number;
  center?: { lat: number; lon: number };
  tags?: Record<string, string>;
};

type Place = {
  id: string;
  name: string;
  lat: number;
  lon: number;
  amenity: string;
  tags: Record<string, string>;
};

function toPlace(el: OsmElement): Place | null {
  const lat = el.lat ?? el.center?.lat;
  const lon = el.lon ?? el.center?.lon;
  const tags = el.tags ?? {};
  const name = tags.name?.trim();
  if (!name || lat === undefined || lon === undefined) return null;

  const kept: Record<string, string> = {};
  for (const key of KEEP_TAGS) {
    if (tags[key] !== undefined) kept[key] = tags[key];
  }
  return {
    id: `${el.type}/${el.id}`,
    name,
    lat: Math.round(lat * 1e6) / 1e6,
    lon: Math.round(lon * 1e6) / 1e6,
    amenity: kept.amenity ?? "unknown",
    tags: kept,
  };
}

async function fetchOverpass(): Promise<OsmElement[]> {
  const endpoints = [
    "https://overpass-api.de/api/interpreter",
    "https://overpass.kumi.systems/api/interpreter",
  ];
  let lastError = "no endpoint tried";
  for (const url of endpoints) {
    try {
      const res = await fetch(url, {
        method: "POST",
        headers: {
          "Content-Type": "application/x-www-form-urlencoded",
          "User-Agent": "blr-drive-time-map/1.0 (local dev)",
        },
        body: new URLSearchParams({ data: QUERY }).toString(),
        signal: AbortSignal.timeout(150_000),
      });
      if (!res.ok) {
        lastError = `${url} -> HTTP ${res.status}`;
        continue;
      }
      const data = (await res.json()) as { elements?: OsmElement[] };
      if (!Array.isArray(data.elements)) {
        lastError = `${url} -> no elements array`;
        continue;
      }
      return data.elements;
    } catch (err) {
      lastError = `${url} -> ${String(err)}`;
    }
  }
  throw new Error(`Overpass failed: ${lastError}`);
}

async function main() {
  console.log("asking Overpass for restaurants/bars/pubs in", BBOX);
  const elements = await fetchOverpass();
  const seen = new Set<string>();
  const places: Place[] = [];
  for (const el of elements) {
    const p = toPlace(el);
    if (!p) continue;
    const dedupeKey = `${p.name.toLowerCase()}|${p.lat.toFixed(3)}|${p.lon.toFixed(3)}`;
    if (seen.has(dedupeKey)) continue;
    seen.add(dedupeKey);
    places.push(p);
  }
  places.sort((a, b) => a.name.localeCompare(b.name));

  const byCategory: Record<string, number> = {};
  for (const p of places) byCategory[p.amenity] = (byCategory[p.amenity] ?? 0) + 1;

  const out = {
    fetched_at: new Date().toISOString(),
    source: "OpenStreetMap via Overpass API (ODbL)",
    bbox: BBOX,
    count: places.length,
    by_category: byCategory,
    places,
  };
  await writeFile(OUT, JSON.stringify(out));
  console.log(`saved ${places.length} named places to ${OUT}`);
  console.log("by category:", byCategory);
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
