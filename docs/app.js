(() => {
"use strict";

const MAX_POINTS = 5;
const VALID_MINUTES = [10, 20, 30, 45, 60];
const VALID_CATS = ["all", "restaurant", "restobar", "bar", "pub"];
const STOPS = ["#b9f0dd", "#5ad3b4", "#1fa98f", "#0b6c63"];
const HINT_KEY = "blr-meet-hint-dismissed";
const CAT_LABELS = { restaurant: "Restaurant", restobar: "Restobar", bar: "Bar", pub: "Pub" };
const CAT_PLURAL = { restaurant: "restaurants", restobar: "restobars", bar: "bars", pub: "pubs" };
const EMPTY_FC = { type: "FeatureCollection", features: [] };
const BLANK_STYLE = {
  version: 8,
  sources: {},
  layers: [{ id: "paper", type: "background", paint: { "background-color": "#f2e7ce" } }],
};
const OVERLAY_SOURCE_IDS = new Set(["live", "venues", "mask", "boundary"]);

const params = new URLSearchParams(location.search);
const DEBUG = params.get("debug") === "1";
const REDUCED = window.matchMedia("(prefers-reduced-motion: reduce)");
const NARROW = window.matchMedia("(max-width: 780px)");
const NUMBER = new Intl.NumberFormat("en-US");

function validLatLon(lat, lon) {
  return Number.isFinite(lat) && Number.isFinite(lon) &&
    lat > 12.5 && lat < 13.4 && lon > 77.2 && lon < 78.0;
}

function parsePoint(raw) {
  const parts = String(raw).split(",");
  if (parts.length !== 2) return null;
  const lat = Number(parts[0]);
  const lon = Number(parts[1]);
  return validLatLon(lat, lon) ? { lat, lon } : null;
}

let rawPoints = params.getAll("p").map(parsePoint).filter(Boolean).slice(0, MAX_POINTS);
if (!rawPoints.length && params.has("lat") && params.has("lon")) {
  const legacy = parsePoint(`${params.get("lat")},${params.get("lon")}`);
  if (legacy) rawPoints = [legacy];
}

let activeCat = VALID_CATS.includes(params.get("cat")) ? params.get("cat") : "all";
let searchQuery = params.get("q") || "";
let MINUTES = VALID_MINUTES.includes(Number(params.get("min"))) ? Number(params.get("min")) : 20;

let hintDismissed = false;
try { hintDismissed = localStorage.getItem(HINT_KEY) === "1"; } catch (e) { /* storage disabled */ }

const mapEl = document.getElementById("map");
const cardEl = document.getElementById("card");
const titleEl = document.getElementById("title");
const statusEl = document.getElementById("status");
const clearBtn = document.getElementById("clear");
const shareBtn = document.getElementById("share");
const summaryTime = document.getElementById("summary-time");
const summaryPoints = document.getElementById("summary-points");
const hereBtn = document.getElementById("here");
const ticksEl = document.getElementById("ticks");

const loadPanel = document.getElementById("load-panel");
const loadLabel = document.getElementById("load-label");
const loadPct = document.getElementById("load-pct");
const loadDetail = document.getElementById("load-detail");
const loadTrack = document.getElementById("load-track");
const loadFill = document.getElementById("load-fill");

const placesPanel = document.getElementById("places");
const placesCount = document.getElementById("places-count");
const placesSub = document.getElementById("places-sub");
const basemapNote = document.getElementById("basemap-note");
const filtersEl = document.getElementById("filters");
const searchWrap = document.getElementById("search-wrap");
const placeSearch = document.getElementById("place-search");
const placesBody = document.getElementById("places-body");
const skeletons = document.getElementById("skeletons");
const placesState = document.getElementById("places-state");
const placesStateTitle = document.getElementById("places-state-title");
const placesStateText = document.getElementById("places-state-text");
const stateAction = document.getElementById("state-action");
const venueList = document.getElementById("venue-list");
const placesAnnounce = document.getElementById("places-announce");
const sheetToggle = document.getElementById("sheet-toggle");
const sheetToggleLabel = document.getElementById("sheet-toggle-label");
const sheetStatus = document.getElementById("sheet-status");

const errorCard = document.getElementById("error-card");
const errorTitle = document.getElementById("error-title");
const errorText = document.getElementById("error-text");
const errorRetry = document.getElementById("error-retry");

const snackbar = document.getElementById("snackbar");
const snackbarText = document.getElementById("snackbar-text");
const snackbarAction = document.getElementById("snackbar-action");

const points = rawPoints.map(p => ({ lat: p.lat, lon: p.lon }));
let markers = [];
let lastPlaces = [];
let currentList = [];
let selectedKey = null;
let venueMarker = null;
let sheetExpanded = false;
let searchTimer = 0;
let filterOverflowRaf = 0;
let stateActionFn = null;
let stateTick = 0;

let CITY = null;
let CITY_BOUNDS = null;
let BOUNDARY = null;
let MASK = null;
let preloadPromise = null;
let overlayReady = false;
let styleReady = false;
let fallbackApplied = false;
let basemapUnavailable = false;
let initialFitDone = false;
let liveFc = EMPTY_FC;

let worker = null;
let workerEpoch = 0;
let workerReady = false;
let inFlight = null;
let queued = false;
let nextQueryId = 1;

let errorKind = null;
let errorRetryFn = null;
let snackbarMode = null;
let toastTimer = 0;
let hintTimer = 0;

function debugLog(...args) {
  if (DEBUG) console.log(...args);
}

function errMessage(err) {
  if (!err) return "Unknown error";
  if (typeof err === "string") return err;
  if (err.message) return String(err.message);
  try { return String(err); } catch (e) { return "Unknown error"; }
}

function shortError(raw, limit = 140) {
  const text = String(raw == null ? "" : raw).replace(/\s+/g, " ").trim() || "Unknown error";
  return text.length > limit ? text.slice(0, limit - 1) + "…" : text;
}

function rampFor(minutes) {
  const step = minutes / 4;
  return ["step", ["get", "min"], STOPS[0], step, STOPS[1], step * 2, STOPS[2], step * 3, STOPS[3]];
}

function pointsPhrase(n) {
  if (n === 1) return "your start point";
  if (n === 2) return "both points";
  return `all ${n} points`;
}

function nextMinutes() {
  return VALID_MINUTES.find(m => m > MINUTES) ?? null;
}

function titleCase(text) {
  return String(text).replace(/\b[a-z]/g, ch => ch.toUpperCase());
}

function pointKey(p) {
  return `${Number(p.lat).toFixed(5)}|${Number(p.lon).toFixed(5)}`;
}

function formatBytes(n) {
  const value = Number(n);
  if (!Number.isFinite(value) || value <= 0) return "0 KB";
  if (value >= 1048576) return (value / 1048576).toFixed(1) + " MB";
  if (value >= 1024) return Math.round(value / 1024) + " KB";
  return Math.round(value) + " B";
}

function announce(text) {
  placesAnnounce.textContent = "";
  window.setTimeout(() => { placesAnnounce.textContent = text; }, 30);
}

function setStatusLines(strongText, firstRest, secondLine) {
  statusEl.replaceChildren();
  if (strongText !== null) {
    const strong = document.createElement("strong");
    strong.textContent = String(strongText);
    statusEl.append(strong);
  }
  statusEl.append(document.createTextNode(firstRest));
  if (secondLine) {
    statusEl.append(document.createElement("br"), document.createTextNode(secondLine));
  }
  copyStatusToSheet();
}

function stateParams(includeDebug) {
  const next = new URLSearchParams();
  points.forEach(p => next.append("p", `${p.lat.toFixed(4)},${p.lon.toFixed(4)}`));
  next.set("min", String(MINUTES));
  if (activeCat !== "all") next.set("cat", activeCat);
  if (searchQuery.trim()) next.set("q", searchQuery.trim());
  if (includeDebug && DEBUG) next.set("debug", "1");
  return next;
}

function syncUrl() {
  const query = stateParams(true).toString();
  try {
    history.replaceState(null, "", query ? `?${query}` : location.pathname);
  } catch (e) {
    /* history can be unavailable in sandboxed frames */
  }
}

function buildShareUrl() {
  const base = location.href.split(/[?#]/)[0];
  const query = stateParams(false).toString();
  return query ? `${base}?${query}` : base;
}

function updateSummary() {
  summaryTime.textContent = `${MINUTES} min`;
  if (points.length === 0) summaryPoints.textContent = "no points yet";
  else if (points.length === 1) summaryPoints.textContent = "1 of 5 points";
  else summaryPoints.textContent = `${points.length} of 5 points`;
}

function syncClear() {
  clearBtn.disabled = points.length === 0;
}

function updateSheetTimes() {
  document.querySelectorAll("#times button, #sheet-times button").forEach(button => {
    const on = Number(button.dataset.min) === MINUTES;
    button.classList.toggle("on", on);
    button.setAttribute("aria-pressed", String(on));
  });
}

/* ------------------------------------------------------------------ */
/* Map + overlays                                                      */
/* ------------------------------------------------------------------ */

let map = null;
let mapInitError = "";
try {
  if (typeof maplibregl === "undefined") throw new Error("MapLibre failed to load.");
  map = new maplibregl.Map({
    container: "map",
    style: "style.json",
    center: [77.60, 12.97],
    zoom: 11.6,
    minZoom: 9.5,
    attributionControl: { compact: true },
  });
  map.addControl(new maplibregl.NavigationControl({ showCompass: false }), "bottom-right");
} catch (e) {
  mapInitError = errMessage(e);
  map = null;
}

function onMap(event, handler) {
  if (map) map.on(event, handler);
}

let lastCursor = "";
function setCursor(cursor) {
  if (!map || lastCursor === cursor) return;
  lastCursor = cursor;
  const canvas = map.getCanvas();
  if (canvas) canvas.style.cursor = cursor;
}

function renderedVenueAt(point) {
  if (!overlayReady || !map || !map.getLayer("venue-dots")) return null;
  try {
    const layers = ["venue-dots"];
    if (map.getLayer("venue-selected")) layers.push("venue-selected");
    return map.queryRenderedFeatures(point, { layers })[0] || null;
  } catch (e) {
    return null;
  }
}

onMap("click", (e) => {
  const venueFeature = renderedVenueAt(e.point);
  if (venueFeature) {
    const key = venueFeature.properties && venueFeature.properties.key;
    const idx = currentList.findIndex(p => p.key === key);
    if (idx >= 0) selectVenue(idx, { fromMap: true, fly: false });
    return;
  }
  if (!insideCity(e.lngLat)) {
    setTransientStatus("That is outside Bengaluru. Pick a point inside the outline.");
    return;
  }
  addPoint(e.lngLat.lat, e.lngLat.lng);
});

onMap("contextmenu", (e) => {
  if (e && typeof e.preventDefault === "function") e.preventDefault();
  if (e && e.originalEvent && typeof e.originalEvent.preventDefault === "function") e.originalEvent.preventDefault();
  if (points.length) clearPoints({ announceClear: true });
});

onMap("mousemove", (e) => {
  if (!overlayReady || !map) return;
  setCursor(renderedVenueAt(e.point) ? "pointer" : "crosshair");
});

onMap("style.load", () => {
  styleReady = true;
  preloadPromise.then(() => ensureOverlays());
});

onMap("error", (e) => {
  const sourceId = e && e.sourceId;
  if (sourceId && OVERLAY_SOURCE_IDS.has(sourceId)) return;
  markBasemapUnavailable();
  if (!styleReady && !fallbackApplied) applyFallbackStyle();
});

async function loadBoundary() {
  try {
    const res = await fetch("blr-boundary.geojson");
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const data = await res.json();
    const ring = data && data.features && data.features[0] &&
      data.features[0].geometry && data.features[0].geometry.coordinates &&
      data.features[0].geometry.coordinates[0];
    if (!Array.isArray(ring) || !ring.length) throw new Error("empty boundary");
    let w = Infinity, s = Infinity, e = -Infinity, n = -Infinity;
    for (const coord of ring) {
      if (!Array.isArray(coord) || coord.length < 2) continue;
      const x = Number(coord[0]), y = Number(coord[1]);
      if (!Number.isFinite(x) || !Number.isFinite(y)) continue;
      if (x < w) w = x;
      if (x > e) e = x;
      if (y < s) s = y;
      if (y > n) n = y;
    }
    BOUNDARY = data;
    CITY = ring;
    if (Number.isFinite(w) && Number.isFinite(s) && Number.isFinite(e) && Number.isFinite(n)) {
      CITY_BOUNDS = [[w, s], [e, n]];
      if (map) map.setMaxBounds([[w - 0.35, s - 0.06], [e + 0.35, n + 0.06]]);
    }
  } catch (e) {
    debugLog("boundary unavailable:", errMessage(e));
  }
  maybeFitInitial();
}

async function loadMask() {
  try {
    const res = await fetch("blr-mask.geojson");
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const data = await res.json();
    if (!data || !Array.isArray(data.features)) throw new Error("empty mask");
    MASK = data;
  } catch (e) {
    debugLog("mask unavailable:", errMessage(e));
  }
}

preloadPromise = Promise.all([loadBoundary(), loadMask()]);

function insideCity(ll) {
  if (!CITY) return true;
  const x = ll.lng, y = ll.lat;
  let inside = false;
  for (let i = 0, j = CITY.length - 1; i < CITY.length; j = i++) {
    const xi = CITY[i][0], yi = CITY[i][1];
    const xj = CITY[j][0], yj = CITY[j][1];
    if ((yi > y) !== (yj > y) && x < ((xj - xi) * (y - yi)) / (yj - yi) + xi) inside = !inside;
  }
  return inside;
}

function markBasemapUnavailable() {
  if (basemapUnavailable) return;
  basemapUnavailable = true;
  basemapNote.hidden = false;
  window.requestAnimationFrame(() => {
    updateScrollCue();
    positionErrorCard();
  });
}

function applyFallbackStyle() {
  if (fallbackApplied || !map) return;
  fallbackApplied = true;
  basemapUnavailable = true;
  basemapNote.hidden = false;
  styleReady = false;
  overlayReady = false;
  try {
    map.setStyle(BLANK_STYLE, { diff: false });
  } catch (e) {
    fallbackApplied = false;
    debugLog("fallback style failed:", errMessage(e));
  }
}

function ensureOverlays() {
  if (!styleReady || !map) return;
  if (map.getSource("live")) {
    overlayReady = true;
    return;
  }

  map.addSource("live", { type: "geojson", data: liveFc });
  map.addLayer({
    id: "reach-glow", type: "line", source: "live",
    filter: ["!=", ["get", "minor"], 1],
    layout: { "line-cap": "round", "line-join": "round" },
    paint: {
      "line-color": "#39c9aa",
      "line-width": ["interpolate", ["linear"], ["zoom"], 11, 6, 13, 9, 15, 16],
      "line-opacity": 0.22,
      "line-blur": 5,
    },
  });
  map.addLayer({
    id: "reach-casing", type: "line", source: "live",
    filter: ["!=", ["get", "minor"], 1],
    layout: { "line-cap": "round", "line-join": "round" },
    paint: {
      "line-color": "#063f39",
      "line-width": ["interpolate", ["linear"], ["zoom"], 11, 3.4, 13, 4.8, 15, 8.4],
      "line-opacity": 0.42,
    },
  });
  map.addLayer({
    id: "reach-major", type: "line", source: "live",
    filter: ["!=", ["get", "minor"], 1],
    layout: { "line-cap": "round", "line-join": "round" },
    paint: {
      "line-color": rampFor(MINUTES),
      "line-width": ["interpolate", ["linear"], ["zoom"], 11, 1.8, 13, 2.9, 15, 5.6],
      "line-opacity": 1,
    },
  });
  map.addLayer({
    id: "reach-minor", type: "line", source: "live",
    filter: ["==", ["get", "minor"], 1],
    minzoom: 13.2,
    layout: { "line-cap": "round", "line-join": "round" },
    paint: {
      "line-color": rampFor(MINUTES),
      "line-width": ["interpolate", ["linear"], ["zoom"], 13, 1.2, 16, 3.4],
      "line-opacity": 0.95,
    },
  });

  if (MASK) {
    map.addSource("mask", { type: "geojson", data: MASK });
    map.addLayer({
      id: "outside", type: "fill", source: "mask",
      paint: { "fill-color": "#decfaf", "fill-opacity": 0.72 },
    });
  }
  if (BOUNDARY) {
    map.addSource("boundary", { type: "geojson", data: BOUNDARY });
    map.addLayer({
      id: "boundary-shadow", type: "line", source: "boundary",
      layout: { "line-join": "round" },
      paint: {
        "line-color": "#3a2d18",
        "line-width": ["interpolate", ["linear"], ["zoom"], 10, 14, 14, 30],
        "line-opacity": 0.24,
        "line-blur": 8,
      },
    });
    map.addLayer({
      id: "boundary-halo", type: "line", source: "boundary",
      layout: { "line-join": "round" },
      paint: {
        "line-color": "#fbf4e2",
        "line-width": ["interpolate", ["linear"], ["zoom"], 10, 7, 14, 13],
        "line-opacity": 0.95,
        "line-blur": 1.5,
      },
    });
    map.addLayer({
      id: "boundary", type: "line", source: "boundary",
      layout: { "line-join": "round" },
      paint: {
        "line-color": "#4a3f2d",
        "line-width": ["interpolate", ["linear"], ["zoom"], 10, 1.8, 14, 3.6],
      },
    });
  }

  map.addSource("venues", { type: "geojson", data: EMPTY_FC });
  /* Zoom expressions must stay top-level, so the selected style is a second layer. */
  map.addLayer({
    id: "venue-dots", type: "circle", source: "venues",
    paint: {
      "circle-radius": ["interpolate", ["linear"], ["zoom"], 10, 2.6, 13, 4, 15, 5.6],
      "circle-color": "#4a3f2d",
      "circle-stroke-color": "#fff8ea",
      "circle-stroke-width": 1.2,
      "circle-opacity": 0.94,
    },
  });
  map.addLayer({
    id: "venue-selected", type: "circle", source: "venues",
    filter: ["==", ["get", "selected"], true],
    paint: {
      "circle-radius": ["interpolate", ["linear"], ["zoom"], 10, 5.2, 13, 7.2, 15, 9.2],
      "circle-color": "#d8553b",
      "circle-stroke-color": "#fff8ea",
      "circle-stroke-width": 2.5,
      "circle-opacity": 1,
    },
  });

  overlayReady = true;
  basemapNote.hidden = !basemapUnavailable;
  updateVenueSource();
  setCursor("crosshair");
  applyRamp();
  maybeFitInitial();
  if (points.length && workerReady && !resultsReady && !activeReq && !queued && !errorKind) {
    requestCompute();
  }
}

function applyRamp() {
  if (!map) return;
  const paint = rampFor(MINUTES);
  ["reach-major", "reach-minor"].forEach(id => {
    if (map.getLayer(id)) map.setPaintProperty(id, "line-color", paint);
  });
}

function maybeFitInitial() {
  if (!overlayReady || initialFitDone) return;
  if (points.length) {
    framePoints(false);
    return;
  }
  if (!CITY_BOUNDS) return;
  initialFitDone = true;
  map.fitBounds(CITY_BOUNDS, { padding: computeMapPadding(), duration: 0 });
}

function computeMapPadding() {
  const w = window.innerWidth;
  const h = window.innerHeight;
  if (NARROW.matches) {
    const sheetRect = placesPanel.getBoundingClientRect();
    const cardStyle = window.getComputedStyle(cardEl);
    const cardVisible = cardStyle.display !== "none" && cardStyle.visibility !== "hidden";
    const cardRect = cardEl.getBoundingClientRect();
    const sheetTop = sheetRect.height > 0 ? sheetRect.top : h;
    let top = cardVisible && cardRect.height > 0 ? Math.round(cardRect.bottom + 14) : 24;
    let bottom = Math.round(h - sheetTop + 14);
    const minView = 120;
    if (top + bottom > h - minView) {
      const excess = top + bottom - (h - minView);
      const reducibleTop = Math.max(0, top - 20);
      const reducibleBottom = Math.max(0, bottom - 20);
      const total = reducibleTop + reducibleBottom;
      if (total > 0) {
        const cutTop = Math.min(reducibleTop, excess * (reducibleTop / total));
        top = Math.round(top - cutTop);
        bottom = Math.round(bottom - (excess - cutTop));
      }
    }
    return { top: Math.max(0, top), bottom: Math.max(0, bottom), left: 16, right: 16 };
  }

  const cardRect = cardEl.getBoundingClientRect();
  const panelRect = placesPanel.getBoundingClientRect();
  let left = Math.round(cardRect.right + 14);
  let right = Math.round(w - panelRect.left + 66);
  if (left + right > w - 180) {
    const excess = left + right - (w - 180);
    const reducibleRight = Math.max(0, right - (w - panelRect.left + 10));
    const cutRight = Math.min(reducibleRight, excess);
    right -= cutRight;
    left = Math.max(Math.round(cardRect.right + 8), left - (excess - cutRight));
  }
  return { top: 40, bottom: 44, left, right };
}

function resetPadding() {
  if (map && map.setPadding) map.setPadding({ top: 0, right: 0, bottom: 0, left: 0 });
}

function updateMapPadding() {
  /* Camera padding is passed explicitly to each camera move. */
  positionErrorCard();
}

function framePoints(animate = true) {
  if (!map || !points.length) return;
  initialFitDone = true;
  map.stop();
  resetPadding();
  const padding = computeMapPadding();
  if (points.length === 1) {
    const center = [points[0].lon, points[0].lat];
    if (REDUCED.matches || !animate) {
      map.jumpTo({ center, zoom: 12.4, padding });
    } else {
      map.flyTo({ center, zoom: 12.4, speed: 0.9, essential: true, padding });
    }
    return;
  }
  const bounds = new maplibregl.LngLatBounds();
  points.forEach(p => bounds.extend([p.lon, p.lat]));
  map.fitBounds(bounds, {
    padding,
    maxZoom: 13,
    duration: animate && !REDUCED.matches ? 650 : 0,
  });
}

function dropMarker(lon, lat, num) {
  const el = document.createElement("div");
  el.className = "pin";
  el.innerHTML = `<svg width="30" height="38" viewBox="0 0 30 38" aria-hidden="true" focusable="false">
    <path d="M15 1.5C7.5 1.5 2 7 2 13.8 2 22.4 15 36.5 15 36.5S28 22.4 28 13.8C28 7 22.5 1.5 15 1.5Z"
          fill="#d8553b" stroke="#fff8ea" stroke-width="2.5"/>
    <circle cx="15" cy="13.8" r="6.2" fill="#fff8ea"/>
    <text x="15" y="16.9" text-anchor="middle" font-family="Instrument Sans, ui-sans-serif, system-ui, sans-serif"
          font-size="9" font-weight="700" fill="#b8432c">${num}</text>
  </svg>`;
  el.style.cssText = "line-height:0;filter:drop-shadow(0 3px 3px rgba(47,34,14,.35))";
  const marker = new maplibregl.Marker({ element: el, anchor: "bottom" }).setLngLat([lon, lat]).addTo(map);
  markers.push(marker);
}

/* ------------------------------------------------------------------ */
/* Query results, places list and status                               */
/* ------------------------------------------------------------------ */

const DEFAULT_PLACES_SUB = "Restaurants, restobars, bars and pubs inside your drive time.";

let resultsReady = false;
let querySeq = 0;
let lastMeta = null;
let graphNodes = 0;
let graphEdges = 0;
let sharing = false;
let toastAction = null;

function formatInt(n) {
  const v = Number(n);
  return NUMBER.format(Number.isFinite(v) ? Math.max(0, Math.round(v)) : 0);
}

function debugNum(n) {
  const v = Number(n);
  if (!Number.isFinite(v)) return "0";
  return Number.isInteger(v) ? String(v) : String(Math.round(v * 100) / 100);
}

function numericOr(value, fallback) {
  const v = Number(value);
  return Number.isFinite(v) ? v : fallback;
}

function formatMeters(m) {
  const v = Number(m);
  if (!Number.isFinite(v) || v < 0) return "";
  if (v >= 1000) return (v / 1000).toFixed(2) + " km";
  return v.toFixed(1) + " m";
}

function bandFor(min, minutes) {
  const total = Math.max(1, Number(minutes) || 1);
  const ratio = Math.max(0, Number(min) || 0) / total;
  return Math.min(3, Math.max(0, Math.floor(ratio * 4)));
}

function placeCategoryLabel(category) {
  return CAT_LABELS[category] || (category ? titleCase(category) : "Place");
}

function placeMeta(place) {
  const parts = [placeCategoryLabel(place.category)];
  if (place.area) parts.push(place.area);
  if (place.cuisine && String(place.cuisine).toLowerCase() !== place.category) parts.push(place.cuisine);
  return parts.join(" · ");
}

function copyStatusToSheet() {
  if (!sheetStatus || !statusEl) return;
  sheetStatus.replaceChildren();
  for (const node of statusEl.childNodes) sheetStatus.append(node.cloneNode(true));
}

function setStatusPlain(text) {
  statusEl.textContent = text;
  copyStatusToSheet();
}

function setTransientStatus(text) {
  setStatusPlain(text);
  announce(text);
}

function updateTitle() {
  titleEl.textContent = MINUTES === 60 ? "An Hour Out of Here" : `${MINUTES} Minutes Out of Here`;
  document.title = `${titleEl.textContent} · blr drive time`;
}

function updateTicks() {
  const spans = ticksEl.querySelectorAll("span");
  if (spans.length < 3) return;
  spans[0].textContent = "0";
  spans[1].textContent = String(Math.round(MINUTES / 2));
  spans[2].textContent = `${MINUTES}\u00a0min`;
}

function setSkeletons(show) {
  skeletons.hidden = !show;
  if (show) {
    placesState.hidden = true;
    venueList.hidden = true;
  }
}

function showPlacesState(title, text, actionLabel, actionFn) {
  setSkeletons(false);
  placesState.hidden = false;
  placesStateTitle.textContent = title;
  placesStateText.textContent = text;
  stateActionFn = typeof actionFn === "function" ? actionFn : null;
  if (actionLabel && stateActionFn) {
    stateAction.textContent = actionLabel;
    stateAction.hidden = false;
  } else {
    stateAction.textContent = "";
    stateAction.hidden = true;
  }
  venueList.hidden = true;
}

function setFiltersVisible(visible) {
  filtersEl.hidden = !visible;
  searchWrap.hidden = !visible;
  if (!visible) filtersEl.classList.remove("can-scroll-right");
  syncSearchInputState();
}

function syncSearchInputState() {
  searchWrap.dataset.empty = searchQuery.trim() ? "false" : "true";
}

function normalizePlace(raw, idx, seen) {
  if (!raw || typeof raw !== "object") return null;
  const lat = Number(raw.lat);
  const lon = Number(raw.lon);
  const min = Number(raw.min);
  if (!Number.isFinite(lat) || !Number.isFinite(lon) || lat < -90 || lat > 90 || lon < -180 || lon > 180) return null;
  if (!Number.isFinite(min) || min < 0 || min > 100000) return null;
  const name = typeof raw.name === "string" && raw.name.trim() ? raw.name.trim() : "Unnamed place";
  const category = typeof raw.category === "string" ? raw.category.trim().toLowerCase() : "";
  const area = typeof raw.area === "string" ? raw.area.trim() : "";
  const cuisine = typeof raw.cuisine === "string" ? raw.cuisine.trim() : "";
  let baseKey = "";
  if (typeof raw.key === "string" && raw.key.trim()) baseKey = raw.key.trim();
  else if (raw.id !== undefined && raw.id !== null && String(raw.id)) baseKey = "id:" + String(raw.id);
  else baseKey = `${lat.toFixed(5)}|${lon.toFixed(5)}|${name}`;
  let key = baseKey;
  let suffix = 1;
  while (seen.has(key)) {
    suffix += 1;
    key = `${baseKey}#${suffix}`;
  }
  seen.add(key);
  const place = Object.assign({}, raw, { key, name, lat, lon, min, category, area, cuisine });
  return place;
}

function deriveWorstMinutes(meta, places, features) {
  if (meta && typeof meta === "object") {
    const keys = ["worst_minutes", "worst_min", "max_minutes", "max_min", "worstMinutes", "worst"];
    for (const k of keys) {
      if (meta[k] !== undefined && meta[k] !== null && typeof meta[k] !== "object") {
        const v = Number(meta[k]);
        if (Number.isFinite(v)) return v;
      }
    }
  }
  let worst = null;
  for (const p of places) {
    const v = Number(p.min);
    if (Number.isFinite(v) && (worst === null || v > worst)) worst = v;
  }
  if (worst !== null) return worst;
  for (const f of features) {
    const v = Number(f && f.properties && f.properties.min);
    if (Number.isFinite(v) && (worst === null || v > worst)) worst = v;
  }
  return worst === null ? 0 : worst;
}

function logQueryMeta(meta, places, features) {
  if (!DEBUG) return;
  const m = meta && typeof meta === "object" ? meta : {};
  const edges = numericOr(m.edges, features.length);
  const placeCount = numericOr(m.places, places.length);
  const worst = deriveWorstMinutes(m, places, features);
  debugLog(`query meta: ${debugNum(edges)} edges, ${debugNum(placeCount)} places, worst ${debugNum(worst)} min`);
}

function getFilteredPlaces() {
  const terms = searchQuery.trim().toLowerCase().split(/\s+/).filter(Boolean);
  return lastPlaces.filter((p) => {
    if (activeCat !== "all" && p.category !== activeCat) return false;
    if (!terms.length) return true;
    const hay = `${p.name} ${p.area} ${p.cuisine} ${p.category}`.toLowerCase();
    return terms.every((term) => hay.includes(term));
  });
}

function updateFilterUI() {
  const counts = { all: 0, restaurant: 0, restobar: 0, bar: 0, pub: 0 };
  if (resultsReady) {
    counts.all = lastPlaces.length;
    for (const p of lastPlaces) {
      if (Object.prototype.hasOwnProperty.call(counts, p.category) && p.category !== "all") counts[p.category] += 1;
    }
  }
  filtersEl.querySelectorAll("button[data-cat]").forEach((btn) => {
    const cat = btn.dataset.cat;
    const on = cat === activeCat;
    btn.classList.toggle("on", on);
    btn.setAttribute("aria-pressed", String(on));
    const countEl = btn.querySelector(".filter-count");
    if (countEl) countEl.textContent = resultsReady ? String(counts[cat] ?? 0) : "";
  });
}

function clearVenueSelection() {
  selectedKey = null;
  if (venueMarker) {
    try { venueMarker.remove(); } catch (e) { /* already gone */ }
    venueMarker = null;
  }
  document.querySelectorAll(".venue.selected").forEach((row) => row.classList.remove("selected"));
  updateVenueSource();
}

function showVenuePin(place) {
  if (venueMarker) {
    try { venueMarker.remove(); } catch (e) { /* already gone */ }
    venueMarker = null;
  }
  if (!map || !place) return;
  const el = document.createElement("div");
  el.className = "place-pin";
  el.innerHTML = `<svg width="26" height="26" viewBox="0 0 26 26" aria-hidden="true" focusable="false">
    <circle cx="13" cy="13" r="11" fill="#d8553b" stroke="#fff8ea" stroke-width="3"/>
    <circle cx="13" cy="13" r="4" fill="#fff8ea"/>
    <circle cx="13" cy="13" r="1.8" fill="#b8432c"/>
  </svg>`;
  el.style.cssText = "line-height:0;filter:drop-shadow(0 2px 3px rgba(47,34,14,.35))";
  venueMarker = new maplibregl.Marker({ element: el, anchor: "center" }).setLngLat([place.lon, place.lat]).addTo(map);
}

function updateVenueSource() {
  if (!overlayReady || !map) return;
  let source;
  try { source = map.getSource("venues"); } catch (e) { source = null; }
  if (!source || typeof source.setData !== "function") return;
  const features = currentList.map((place, idx) => ({
    type: "Feature",
    id: idx + 1,
    properties: {
      key: place.key,
      name: place.name,
      min: place.min,
      selected: place.key === selectedKey,
    },
    geometry: { type: "Point", coordinates: [place.lon, place.lat] },
  }));
  try {
    source.setData({ type: "FeatureCollection", features });
  } catch (e) {
    debugLog("venue source update skipped:", errMessage(e));
  }
}

function ensureVenueVisible(key) {
  const btn = Array.from(venueList.querySelectorAll(".venue-btn")).find((b) => b.dataset.key === key);
  if (!btn) return;
  const bodyRect = placesBody.getBoundingClientRect();
  const rect = btn.getBoundingClientRect();
  if (rect.top < bodyRect.top) placesBody.scrollTop -= (bodyRect.top - rect.top) + 4;
  else if (rect.bottom > bodyRect.bottom) placesBody.scrollTop += (rect.bottom - bodyRect.bottom) + 4;
}

function selectVenue(index, opts) {
  opts = opts || {};
  const place = currentList[index];
  if (!place) return;
  selectedKey = place.key;
  venueList.querySelectorAll(".venue").forEach((row) => {
    const btn = row.querySelector(".venue-btn");
    const on = !!btn && btn.dataset.key === selectedKey;
    row.classList.toggle("selected", on);
  });
  updateVenueSource();
  showVenuePin(place);
  ensureVenueVisible(place.key);
  if (opts.fly !== false && map) {
    const padding = computeMapPadding();
    const zoom = Math.max(map.getZoom(), 14.2);
    const center = [place.lon, place.lat];
    if (REDUCED.matches) {
      map.jumpTo({ center, zoom, padding });
    } else {
      map.flyTo({ center, zoom, padding, speed: 0.9, essential: true });
    }
  }
  announce(`${place.name}, ${Math.max(1, Math.round(place.min))} minutes away.`);
  scheduleScrollCue();
}

function showEmptyListState() {
  if (lastPlaces.length === 0) {
    const next = nextMinutes();
    if (next) {
      showPlacesState(
        "No places in range",
        `No restaurants, bars or pubs are reachable within ${MINUTES} min of ${pointsPhrase(points.length)}.`,
        `Try ${next} min`,
        () => setMinutes(next)
      );
    } else {
      showPlacesState(
        "No places in range",
        `No restaurants, bars or pubs are reachable within ${MINUTES} min of ${pointsPhrase(points.length)}. Try another start point.`,
        "",
        null
      );
    }
    return;
  }
  const term = searchQuery.trim();
  const hasQuery = term !== "";
  const hasCat = activeCat !== "all";
  if (hasQuery && hasCat) {
    showPlacesState(
      "No places match this view",
      "Nothing matches both your search and the selected type. Clear them to see every place in range.",
      "Clear filters",
      () => clearAllFilters()
    );
  } else if (hasQuery) {
    showPlacesState(
      `No places match “${shortError(term, 32)}”`,
      "Try a shorter search or a different spelling.",
      "Clear search",
      () => clearSearchOnly()
    );
  } else if (hasCat) {
    showPlacesState(
      `No ${CAT_PLURAL[activeCat] || "places"} in range`,
      `Nothing in this category is reachable within ${MINUTES} min. Show all places or try a longer drive time.`,
      "Show all places",
      () => setCategory("all")
    );
  } else {
    showPlacesState("No places in range", "Try a longer drive time or another start point.", "", null);
  }
}

function renderVenueList(list) {
  currentList = list;
  setSkeletons(false);
  venueList.replaceChildren();
  if (!list.length) {
    updateVenueSource();
    showEmptyListState();
    scheduleScrollCue();
    return;
  }
  placesState.hidden = true;
  stateAction.hidden = true;
  stateActionFn = null;
  venueList.hidden = false;

  const frag = document.createDocumentFragment();
  list.forEach((place) => {
    const minutesLabel = Math.max(1, Math.round(place.min));
    const li = document.createElement("li");
    li.className = "venue" + (place.key === selectedKey ? " selected" : "");

    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "venue-btn";
    btn.dataset.key = place.key;
    btn.setAttribute("aria-label", `${place.name}, ${placeCategoryLabel(place.category)}, ${minutesLabel} minutes away${place.key === selectedKey ? ", selected" : ""}`);

    const main = document.createElement("span");
    main.className = "venue-main";
    const nameEl = document.createElement("span");
    nameEl.className = "venue-name";
    nameEl.textContent = place.name;
    const metaEl = document.createElement("span");
    metaEl.className = "venue-meta";
    metaEl.textContent = placeMeta(place);
    main.append(nameEl, metaEl);

    const time = document.createElement("span");
    time.className = "venue-time band-" + bandFor(place.min, MINUTES);
    const strong = document.createElement("strong");
    strong.textContent = String(minutesLabel);
    time.append(strong, document.createTextNode(" min"));

    btn.append(main, time);
    li.append(btn);
    frag.append(li);
  });
  venueList.append(frag);
  updateVenueSource();
  scheduleScrollCue();
}

function applyFilters() {
  if (!resultsReady) return;
  const list = getFilteredPlaces();
  const hasAny = lastPlaces.length > 0;
  setFiltersVisible(hasAny);
  updateFilterUI();
  placesCount.hidden = !hasAny;
  if (hasAny) placesCount.textContent = String(list.length);
  placesSub.textContent = points.length
    ? `Within ${MINUTES} min of ${pointsPhrase(points.length)}, soonest first.`
    : DEFAULT_PLACES_SUB;
  if (selectedKey && !list.some((p) => p.key === selectedKey)) clearVenueSelection();
  renderVenueList(list);
  scheduleScrollCue();
}

function updateResultStatus(minutes) {
  const edgeCount = numericOr(lastMeta && lastMeta.edges, liveFc.features.length);
  const snapRaw = lastMeta && lastMeta.snap_m;
  const snap = snapRaw === undefined || snapRaw === null ? NaN : Number(snapRaw);
  if (edgeCount <= 0 && lastPlaces.length === 0) {
    setStatusPlain(`Nothing reachable within ${minutes} min of ${pointsPhrase(points.length)}. Try a longer time or another point.`);
    return;
  }
  const second = Number.isFinite(snap) && snap >= 0
    ? `Worst start is ${formatMeters(snap)} from the nearest road.`
    : "";
  setStatusLines(
    formatInt(edgeCount),
    ` road segment${edgeCount === 1 ? "" : "s"} ${pointsPhrase(points.length)} can reach within ${minutes} min.`,
    second || null
  );
}

function resetToEmptyState() {
  placesSub.textContent = DEFAULT_PLACES_SUB;
  setFiltersVisible(false);
  placesCount.hidden = true;
  updateFilterUI();
  showPlacesState(
    "No start points yet",
    "Click the map or pick a preset to see what you can reach.",
    "Start at MG Road",
    () => { addPoint(12.9757, 77.6065); }
  );
  scheduleScrollCue();
}

function clearResultsForFailure() {
  resultsReady = false;
  lastPlaces = [];
  currentList = [];
  lastMeta = null;
  liveFc = EMPTY_FC;
  selectedKey = null;
  if (venueMarker) {
    try { venueMarker.remove(); } catch (e) { /* already gone */ }
    venueMarker = null;
  }
  if (overlayReady && map) {
    try {
      const src = map.getSource("live");
      if (src && typeof src.setData === "function") src.setData(liveFc);
    } catch (e) { /* style may be switching */ }
  }
  updateVenueSource();
  updateFilterUI();
}

function addPoint(lat, lon) {
  const la = Number(lat);
  const lo = Number(lon);
  if (!validLatLon(la, lo) || (CITY && !insideCity({ lat: la, lng: lo }))) {
    setTransientStatus("That is outside Bengaluru. Pick a point inside the outline.");
    return false;
  }
  if (points.length >= MAX_POINTS) {
    setTransientStatus("You can add up to 5 points. Right-click the map or press Clear to start over.");
    return false;
  }
  if (points.some((p) => Math.abs(p.lat - la) < 0.00001 && Math.abs(p.lon - lo) < 0.00001)) {
    setTransientStatus("That point is already on the map.");
    return false;
  }
  points.push({ lat: la, lon: lo });
  if (map) dropMarker(lo, la, points.length);
  updateSummary();
  syncClear();
  syncUrl();
  if (snackbarMode === "hint") hideSnackbarOnly();
  if (errorKind === "query") hideErrorCard(false);
  framePoints(true);
  requestCompute();
  announce(`Start point ${points.length} added.`);
  return true;
}

function clearPoints(opts) {
  opts = opts || {};
  if (!points.length && !markers.length) return;
  points.length = 0;
  markers.forEach((m) => { try { m.remove(); } catch (e) { /* already gone */ } });
  markers = [];
  if (venueMarker) {
    try { venueMarker.remove(); } catch (e) { /* already gone */ }
    venueMarker = null;
  }
  selectedKey = null;
  querySeq += 1;
  queued = false;
  resultsReady = false;
  lastPlaces = [];
  currentList = [];
  lastMeta = null;
  liveFc = EMPTY_FC;
  if (overlayReady && map) {
    try {
      const src = map.getSource("live");
      if (src && typeof src.setData === "function") src.setData(liveFc);
    } catch (e) { /* style may be switching */ }
  }
  updateVenueSource();
  if (errorKind === "query") hideErrorCard(false);
  updateSummary();
  syncClear();
  syncUrl();
  resetToEmptyState();
  setStatusPlain("Click anywhere inside Bengaluru to add a start point.");
  if (opts.announceClear !== false) announce("All start points cleared.");
  showHintIfNeeded();
  if (opts.focusStatus) {
    const target = NARROW.matches && document.body.classList.contains("sheet-open") ? sheetStatus : statusEl;
    try { target.focus({ preventScroll: true }); } catch (e) { target.focus(); }
  }
}

function setMinutes(next) {
  if (!VALID_MINUTES.includes(next)) return;
  if (next === MINUTES) {
    updateSheetTimes();
    return;
  }
  MINUTES = next;
  updateTitle();
  updateTicks();
  updateSheetTimes();
  updateSummary();
  applyRamp();
  if (resultsReady) {
    updateResultStatus(MINUTES);
    applyFilters();
  }
  syncUrl();
  requestCompute();
}

function setCategory(cat) {
  if (!VALID_CATS.includes(cat)) return;
  activeCat = cat;
  updateFilterUI();
  syncUrl();
  if (resultsReady) applyFilters();
  const count = resultsReady ? currentList.length : 0;
  announce(`${cat === "all" ? "All places" : (CAT_LABELS[cat] || cat) + "s"} selected${resultsReady ? `, ${count} shown` : ""}.`);
}

function clearSearchOnly() {
  searchQuery = "";
  placeSearch.value = "";
  syncSearchInputState();
  syncUrl();
  if (resultsReady) applyFilters();
  announce("Search cleared.");
}

function clearAllFilters() {
  activeCat = "all";
  searchQuery = "";
  placeSearch.value = "";
  syncSearchInputState();
  updateFilterUI();
  syncUrl();
  if (resultsReady) applyFilters();
  announce("Filters cleared.");
}

/* ------------------------------------------------------------------ */
/* Loading, errors and worker queries                                  */
/* ------------------------------------------------------------------ */

function resetLoadPanel(label) {
  loadPanel.hidden = false;
  loadLabel.textContent = label;
  loadPct.hidden = true;
  loadPct.textContent = "";
  loadTrack.classList.add("indeterminate");
  loadTrack.removeAttribute("aria-valuenow");
  loadTrack.setAttribute("aria-valuetext", label);
  loadFill.style.width = "";
  loadDetail.hidden = true;
  loadDetail.textContent = "";
}

function handleProgress(msg) {
  if (workerReady) return;
  const phase = msg && msg.phase;
  if (phase === "download-graph") {
    const loaded = Math.max(0, numericOr(msg.loaded, 0));
    const total = Math.max(0, numericOr(msg.total, 0));
    const cached = msg.cached === true;
    loadPanel.hidden = false;
    if (cached) {
      loadLabel.textContent = "Loading saved road graph…";
      loadPct.hidden = true;
      loadPct.textContent = "";
      loadTrack.classList.add("indeterminate");
      loadTrack.removeAttribute("aria-valuenow");
      loadTrack.setAttribute("aria-valuetext", "Loading saved road graph");
      loadFill.style.width = "";
      loadDetail.textContent = loaded > 0 ? `${formatBytes(loaded)} from cache` : "";
      loadDetail.hidden = !loadDetail.textContent;
    } else if (total > 0) {
      const pct = Math.max(0, Math.min(100, Math.round((loaded / total) * 100)));
      loadLabel.textContent = `Downloading road graph… ${pct}%`;
      loadPct.hidden = false;
      loadPct.textContent = `${pct}%`;
      loadTrack.classList.remove("indeterminate");
      loadTrack.setAttribute("aria-valuenow", String(pct));
      loadTrack.setAttribute("aria-valuetext", `Downloading road graph, ${pct}%`);
      loadFill.style.width = `${pct}%`;
      loadDetail.textContent = `${formatBytes(loaded)} of ${formatBytes(total)}`;
      loadDetail.hidden = false;
    } else {
      loadLabel.textContent = "Downloading road graph…";
      loadPct.hidden = true;
      loadPct.textContent = "";
      loadTrack.classList.add("indeterminate");
      loadTrack.removeAttribute("aria-valuenow");
      loadTrack.setAttribute("aria-valuetext", "Downloading road graph");
      loadFill.style.width = "";
      loadDetail.textContent = loaded > 0 ? `${formatBytes(loaded)} downloaded` : "";
      loadDetail.hidden = !loadDetail.textContent;
    }
  } else if (phase === "init") {
    resetLoadPanel("Preparing roads and places…");
  }
}

function showQueryLoading() {
  setSkeletons(true);
  filtersEl.hidden = true;
  searchWrap.hidden = true;
  filtersEl.classList.remove("can-scroll-right");
  placesCount.hidden = true;
  placesSub.textContent = DEFAULT_PLACES_SUB;
  setStatusPlain("Finding reachable roads and places…");
}

function showErrorCard(kind, title, message, retryFn) {
  hideSnackbarOnly();
  errorKind = kind;
  errorTitle.textContent = title;
  errorText.textContent = message;
  errorRetryFn = typeof retryFn === "function" ? retryFn : null;
  errorCard.hidden = false;
  positionErrorCard();
}

function hideErrorCard(focusStatus) {
  errorCard.hidden = true;
  errorKind = null;
  errorRetryFn = null;
  if (focusStatus) {
    const target = NARROW.matches && document.body.classList.contains("sheet-open") ? sheetStatus : statusEl;
    try { target.focus({ preventScroll: true }); } catch (e) { target.focus(); }
  }
}

function withRetryHint(reason) {
  let text = shortError(reason, 200).replace(/[.\s]+$/, "");
  if (!text) text = "Unknown error";
  return `${text}. Check your connection, then try again.`;
}

function positionErrorCard() {
  if (errorCard.hidden) return;
  const vw = window.innerWidth;
  const vh = window.innerHeight;
  if (!(vw > 0 && vh > 0)) return;
  const cardRect = cardEl.getBoundingClientRect();
  const sheetRect = placesPanel.getBoundingClientRect();
  if (NARROW.matches) {
    const width = Math.max(180, Math.min(420, vw - 24));
    errorCard.style.width = `${width}px`;
    const h = errorCard.offsetHeight || 150;
    const cardVisible = window.getComputedStyle(cardEl).display !== "none" && cardRect.height > 0;
    const sheetTop = sheetRect.height > 0 ? sheetRect.top : vh;
    const start = cardVisible ? Math.round(cardRect.bottom + 10) : 12;
    const maxTop = sheetTop - h - 10;
    const top = Math.max(12, Math.min(start, maxTop));
    errorCard.style.left = `${Math.round((vw - width) / 2)}px`;
    errorCard.style.top = `${Math.round(top)}px`;
    return;
  }
  const freeLeft = cardRect.right + 14;
  const freeRight = sheetRect.left - 14;
  const freeWidth = Math.max(0, freeRight - freeLeft);
  const width = Math.min(420, Math.max(240, freeWidth));
  errorCard.style.width = `${Math.round(width)}px`;
  const h = errorCard.offsetHeight || 110;
  let left;
  if (freeWidth >= 300) left = freeLeft + (freeWidth - width) / 2;
  else left = Math.min(vw - width - 12, Math.max(12, freeLeft));
  const top = Math.max(24, (vh - h) / 2);
  errorCard.style.left = `${Math.round(left)}px`;
  errorCard.style.top = `${Math.round(top)}px`;
}

function requestCompute() {
  if (!points.length) return;
  querySeq += 1;
  if (errorKind === "query") hideErrorCard(false);
  if (!workerReady) return;
  if (inFlight) {
    queued = true;
    return;
  }
  sendQuery();
}

function sendQuery() {
  if (!workerReady || !worker || !points.length) return;
  queued = false;
  const id = nextQueryId++;
  const seq = querySeq;
  const minutes = MINUTES;
  const snapshot = points.map((p) => [p.lat, p.lon]);
  inFlight = { id, seq, minutes, epoch: workerEpoch };
  if (!resultsReady) showQueryLoading();
  else setStatusPlain("Updating reachable roads and places…");
  try {
    worker.postMessage({ id, type: "query", points: snapshot, minutes });
  } catch (e) {
    inFlight = null;
    handleQueryFailure(seq, "Couldn’t send the query to the worker: " + errMessage(e));
  }
}

function applyQueryResult(result, req) {
  const res = result && typeof result === "object" ? result : {};
  const rawFeatures = Array.isArray(res.features) ? res.features : [];
  const features = rawFeatures.filter((f) => f && typeof f === "object" && f.geometry);
  liveFc = { type: "FeatureCollection", features };
  lastMeta = res.meta && typeof res.meta === "object" && !Array.isArray(res.meta) ? res.meta : {};
  const seen = new Set();
  const normalized = [];
  const rawPlaces = Array.isArray(res.places) ? res.places : [];
  rawPlaces.forEach((raw, idx) => {
    const place = normalizePlace(raw, idx, seen);
    if (place) normalized.push(place);
  });
  normalized.sort((a, b) => {
    if (a.min !== b.min) return a.min - b.min;
    return a.name.toLowerCase().localeCompare(b.name.toLowerCase());
  });
  lastPlaces = normalized;
  resultsReady = true;
  setSkeletons(false);
  if (overlayReady && map) {
    try {
      const src = map.getSource("live");
      if (src && typeof src.setData === "function") src.setData(liveFc);
    } catch (e) {
      debugLog("live source update skipped:", errMessage(e));
    }
  }
  updateFilterUI();
  updateResultStatus(req.minutes);
  applyFilters();
  logQueryMeta(lastMeta, lastPlaces, features);
}

function handleQueryFailure(seq, reason) {
  if (seq !== querySeq) return;
  queued = false;
  setSkeletons(false);
  if (!resultsReady) {
    filtersEl.hidden = true;
    searchWrap.hidden = true;
    placesCount.hidden = true;
    placesSub.textContent = DEFAULT_PLACES_SUB;
    showPlacesState("Couldn’t load reachable roads", "Use Retry to try this search again.", "", null);
  }
  setStatusPlain("Couldn’t load reachable roads. Use Retry to try again.");
  showErrorCard("query", "Couldn’t load reachable roads", withRetryHint(reason), () => {
    requestCompute();
  });
  announce("Couldn’t load reachable roads. Retry is available.");
  scheduleScrollCue();
}

function handleQueryReply(msg) {
  if (!inFlight || msg.id !== inFlight.id) return;
  const req = inFlight;
  inFlight = null;
  const isCurrent = req.epoch === workerEpoch && req.seq === querySeq;
  if (msg.ok === true && msg.result && typeof msg.result === "object") {
    if (isCurrent) applyQueryResult(msg.result, req);
    else debugLog("ignored stale query reply");
  } else {
    const reason = msg.ok === true ? "The query returned an empty result." : (msg.error || "The road query failed.");
    if (isCurrent) handleQueryFailure(req.seq, reason);
    else debugLog("ignored stale query failure:", String(reason));
  }
  if (queued && workerReady && points.length > 0 && !errorKind) {
    queued = false;
    sendQuery();
  }
}

function discardWorker() {
  workerEpoch += 1;
  workerReady = false;
  inFlight = null;
  queued = false;
  const old = worker;
  worker = null;
  if (old) {
    old.onmessage = null;
    old.onerror = null;
    old.onmessageerror = null;
    try { old.terminate(); } catch (e) { /* already stopped */ }
  }
}

function startWorker() {
  discardWorker();
  const epoch = workerEpoch;
  workerReady = false;
  inFlight = null;
  queued = false;
  resetLoadPanel("Starting road map…");
  setStatusPlain("Loading road data…");
  if (!resultsReady) {
    placesSub.textContent = DEFAULT_PLACES_SUB;
    filtersEl.hidden = true;
    searchWrap.hidden = true;
    placesCount.hidden = true;
    setSkeletons(true);
  }
  let w = null;
  try {
    if (typeof Worker !== "function") throw new Error("Web Workers aren’t available in this browser.");
    w = new Worker("worker.js");
  } catch (e) {
    handleWorkerFatal("Couldn’t start the road graph worker: " + errMessage(e));
    return;
  }
  worker = w;
  w.onmessage = (ev) => {
    if (epoch !== workerEpoch) return;
    handleWorkerMessage(ev.data);
  };
  w.onerror = (ev) => {
    if (epoch !== workerEpoch) return;
    if (ev && typeof ev.preventDefault === "function") ev.preventDefault();
    const detail = ev && ev.message ? ` ${ev.message}` : "";
    handleWorkerFatal(`The worker script failed to load or crashed.${detail}`);
  };
  w.onmessageerror = () => {
    if (epoch !== workerEpoch) return;
    handleWorkerFatal("The worker sent a message the page could not read.");
  };
}

function handleWorkerReady(msg) {
  workerReady = true;
  graphNodes = numericOr(msg.nodes, 0);
  graphEdges = numericOr(msg.edges, 0);
  loadPanel.hidden = true;
  loadTrack.classList.remove("indeterminate");
  debugLog(`graph loaded: ${graphNodes} nodes, ${graphEdges} edges`);
  if (points.length > 0) {
    requestCompute();
  } else {
    resetToEmptyState();
    setStatusPlain("Click anywhere inside Bengaluru to add a start point.");
    updateSummary();
    syncClear();
    showHintIfNeeded();
    scheduleScrollCue();
  }
}

function handleWorkerFatal(reason) {
  discardWorker();
  hideSnackbarOnly();
  loadPanel.hidden = true;
  loadTrack.classList.remove("indeterminate");
  clearResultsForFailure();
  setSkeletons(false);
  setFiltersVisible(false);
  placesCount.hidden = true;
  placesSub.textContent = DEFAULT_PLACES_SUB;
  showPlacesState("Road map unavailable", "The drive-time engine didn’t start. Use Retry to load it again.", "", null);
  setStatusPlain("Road map unavailable. Use Retry to load it again.");
  showErrorCard("fatal", "Road graph didn’t load", withRetryHint(reason), () => { startWorker(); });
  announce("Road map unavailable. Retry is available.");
  scheduleScrollCue();
}

function handleWorkerMessage(msg) {
  if (!msg || typeof msg !== "object") return;
  if (msg.type === "progress") {
    handleProgress(msg);
    return;
  }
  if (msg.type === "ready") {
    handleWorkerReady(msg);
    return;
  }
  if (msg.type === "fatal") {
    handleWorkerFatal(msg.error || "The road graph failed to load.");
    return;
  }
  if (msg.id !== undefined) {
    handleQueryReply(msg);
  }
}

/* ------------------------------------------------------------------ */
/* Share, clipboard, snackbar hint and toasts                          */
/* ------------------------------------------------------------------ */

function clearSnackbarTimers() {
  if (toastTimer) { window.clearTimeout(toastTimer); toastTimer = 0; }
  if (hintTimer) { window.clearTimeout(hintTimer); hintTimer = 0; }
}

function hideSnackbarOnly() {
  clearSnackbarTimers();
  snackbar.hidden = true;
  snackbarMode = null;
  toastAction = null;
  snackbarAction.hidden = true;
  snackbarAction.textContent = "Got it";
  snackbarText.textContent = "";
}

function showToast(message, opts) {
  opts = opts || {};
  clearSnackbarTimers();
  snackbarMode = "toast";
  toastAction = null;
  snackbar.hidden = false;
  snackbarText.textContent = message;
  if (opts.actionLabel && typeof opts.onAction === "function") {
    snackbarAction.hidden = false;
    snackbarAction.textContent = opts.actionLabel;
    toastAction = opts.onAction;
  } else {
    snackbarAction.hidden = true;
    snackbarAction.textContent = "Got it";
  }
  if (!opts.persistent) {
    toastTimer = window.setTimeout(() => {
      toastTimer = 0;
      if (snackbarMode !== "toast") return;
      hideSnackbarOnly();
      showHintIfNeeded();
    }, opts.duration || 3400);
  }
}

function showHintIfNeeded() {
  if (!workerReady || points.length > 0 || hintDismissed || errorKind || snackbarMode === "toast" || sharing) return;
  clearSnackbarTimers();
  snackbarMode = "hint";
  toastAction = null;
  snackbar.hidden = false;
  snackbarText.textContent = "Pick a point on the map or a preset to see what’s within reach. You can add up to 5 points.";
  snackbarAction.hidden = false;
  snackbarAction.textContent = "Got it";
}

function dismissHint() {
  hintDismissed = true;
  try { localStorage.setItem(HINT_KEY, "1"); } catch (e) { /* storage disabled */ }
  hideSnackbarOnly();
}

async function copyText(text) {
  try {
    if (navigator.clipboard && typeof navigator.clipboard.writeText === "function") {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch (e) {
    /* Permission or insecure context: try the legacy path below. */
  }
  try {
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.setAttribute("readonly", "");
    ta.setAttribute("aria-hidden", "true");
    ta.style.position = "fixed";
    ta.style.top = "0";
    ta.style.left = "-9999px";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.focus();
    ta.select();
    try { ta.setSelectionRange(0, text.length); } catch (e) { /* not supported */ }
    let ok = false;
    try { ok = document.execCommand("copy"); } catch (e) { ok = false; }
    ta.remove();
    return ok;
  } catch (e) {
    return false;
  }
}

async function handleShare() {
  if (sharing) return;
  sharing = true;
  const url = buildShareUrl();
  try {
    if (typeof navigator.share === "function") {
      try {
        await navigator.share({
          title: document.title,
          text: "See what’s within reach in Bengaluru by drive time.",
          url,
        });
        showToast("Link shared.", { duration: 2600 });
        return;
      } catch (err) {
        if (err && err.name === "AbortError") return;
        /* Anything other than a user cancel: fall back to copying. */
      }
    }
    const copied = await copyText(url);
    if (copied) {
      showToast("Link copied to clipboard.", { duration: 2800 });
      announce("Share link copied to clipboard.");
    } else {
      showToast(`Couldn’t copy automatically. Copy this link: ${url}`, {
        persistent: true,
        actionLabel: "Dismiss",
        onAction: () => {},
      });
      announce("Couldn’t copy the link automatically. The link is shown on screen.");
    }
  } finally {
    sharing = false;
  }
}

/* ------------------------------------------------------------------ */
/* Sheet, layout and scroll cues                                       */
/* ------------------------------------------------------------------ */

function setSheet(expanded, opts) {
  opts = opts || {};
  const next = !!expanded && NARROW.matches;
  sheetExpanded = next;
  placesPanel.classList.toggle("expanded", next);
  document.body.classList.toggle("sheet-open", next);
  sheetToggle.setAttribute("aria-expanded", String(next));
  sheetToggle.setAttribute("aria-label", next ? "Collapse places list" : "Expand places list");
  sheetToggleLabel.textContent = next ? "Collapse List" : "Expand List";
  const refresh = () => {
    updateScrollCue();
    positionErrorCard();
  };
  window.requestAnimationFrame(refresh);
  if (!opts.immediate) window.setTimeout(refresh, 200);
}

function updateScrollCue() {
  const more = placesBody.scrollHeight - placesBody.clientHeight - placesBody.scrollTop > 2;
  placesPanel.classList.toggle("has-more", more && !placesBody.hidden);
  const canRight = filtersEl.scrollWidth - filtersEl.clientWidth - filtersEl.scrollLeft > 2;
  filtersEl.classList.toggle("can-scroll-right", canRight && !filtersEl.hidden);
}

function scheduleScrollCue() {
  if (filterOverflowRaf) return;
  filterOverflowRaf = window.requestAnimationFrame(() => {
    filterOverflowRaf = 0;
    updateScrollCue();
  });
}

function syncViewportHeight() {
  const vv = window.visualViewport;
  const useVv = vv && (!vv.scale || Math.abs(vv.scale - 1) < 0.01);
  const h = Math.round(useVv ? vv.height : window.innerHeight);
  if (h > 0) document.documentElement.style.setProperty("--app-h", `${h}px`);
}

function locateMe() {
  if (hereBtn.disabled) return;
  if (!navigator.geolocation || typeof navigator.geolocation.getCurrentPosition !== "function") {
    setTransientStatus("Location isn’t available in this browser. Pick a point on the map instead.");
    return;
  }
  const originalLabel = hereBtn.textContent;
  hereBtn.disabled = true;
  hereBtn.textContent = "Locating…";
  const restore = () => {
    hereBtn.disabled = false;
    hereBtn.textContent = originalLabel;
  };
  navigator.geolocation.getCurrentPosition(
    (pos) => {
      restore();
      const lat = Number(pos.coords.latitude);
      const lon = Number(pos.coords.longitude);
      if (!validLatLon(lat, lon) || !insideCity({ lat, lng: lon })) {
        setTransientStatus("You’re outside Bengaluru. Pick a point on the map instead.");
        return;
      }
      addPoint(lat, lon);
    },
    (err) => {
      restore();
      const msg = err && err.code === 1
        ? "Location permission was denied. Pick a point on the map instead."
        : "Couldn’t get your location. Try again or pick a point on the map.";
      setTransientStatus(msg);
    },
    { enableHighAccuracy: true, timeout: 10000, maximumAge: 60000 }
  );
}

function bindEvents() {
  clearBtn.addEventListener("click", () => {
    clearPoints({ focusStatus: true, announceClear: true });
  });

  shareBtn.addEventListener("click", handleShare);

  errorRetry.addEventListener("click", () => {
    const fn = errorRetryFn;
    hideErrorCard(true);
    if (typeof fn === "function") fn();
  });

  snackbarAction.addEventListener("click", () => {
    if (snackbarMode === "hint") {
      dismissHint();
      return;
    }
    const fn = toastAction;
    hideSnackbarOnly();
    if (typeof fn === "function") fn();
    showHintIfNeeded();
  });

  stateAction.addEventListener("click", () => {
    if (typeof stateActionFn === "function") {
      const fn = stateActionFn;
      fn();
    }
  });

  sheetToggle.addEventListener("click", () => {
    if (!NARROW.matches) return;
    setSheet(!sheetExpanded);
  });

  document.getElementById("presets").addEventListener("click", (e) => {
    const btn = e.target.closest("button[data-lat]");
    if (!btn) return;
    addPoint(Number(btn.dataset.lat), Number(btn.dataset.lon));
  });

  hereBtn.addEventListener("click", locateMe);

  document.querySelectorAll("#times, #sheet-times").forEach((group) => {
    group.addEventListener("click", (e) => {
      const btn = e.target.closest("button[data-min]");
      if (!btn) return;
      setMinutes(Number(btn.dataset.min));
    });
    group.addEventListener("keydown", (e) => {
      if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(e.key)) return;
      const buttons = Array.from(group.querySelectorAll("button:not(:disabled)"));
      const idx = buttons.indexOf(document.activeElement);
      if (idx < 0) return;
      e.preventDefault();
      let nextIdx = idx;
      if (e.key === "ArrowLeft") nextIdx = (idx - 1 + buttons.length) % buttons.length;
      else if (e.key === "ArrowRight") nextIdx = (idx + 1) % buttons.length;
      else if (e.key === "Home") nextIdx = 0;
      else if (e.key === "End") nextIdx = buttons.length - 1;
      buttons[nextIdx].focus();
    });
  });

  filtersEl.addEventListener("click", (e) => {
    const btn = e.target.closest("button[data-cat]");
    if (!btn || btn.disabled) return;
    setCategory(btn.dataset.cat);
  });

  filtersEl.addEventListener("keydown", (e) => {
    if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(e.key)) return;
    const buttons = Array.from(filtersEl.querySelectorAll("button:not(:disabled)"));
    const idx = buttons.indexOf(document.activeElement);
    if (idx < 0) return;
    e.preventDefault();
    let nextIdx = idx;
    if (e.key === "ArrowLeft") nextIdx = (idx - 1 + buttons.length) % buttons.length;
    else if (e.key === "ArrowRight") nextIdx = (idx + 1) % buttons.length;
    else if (e.key === "Home") nextIdx = 0;
    else if (e.key === "End") nextIdx = buttons.length - 1;
    buttons[nextIdx].focus();
  });

  const onSearch = () => {
    searchQuery = placeSearch.value;
    syncSearchInputState();
    if (resultsReady) applyFilters();
    if (searchTimer) window.clearTimeout(searchTimer);
    searchTimer = window.setTimeout(() => {
      searchTimer = 0;
      syncUrl();
      if (resultsReady) {
        const n = currentList.length;
        announce(`${n} place${n === 1 ? "" : "s"} shown.`);
      }
    }, 180);
  };
  placeSearch.addEventListener("input", onSearch);
  placeSearch.addEventListener("search", onSearch);

  venueList.addEventListener("click", (e) => {
    const btn = e.target.closest(".venue-btn");
    if (!btn) return;
    const idx = currentList.findIndex((p) => p.key === btn.dataset.key);
    if (idx >= 0) selectVenue(idx);
  });

  placesBody.addEventListener("scroll", scheduleScrollCue, { passive: true });
  filtersEl.addEventListener("scroll", scheduleScrollCue, { passive: true });
  placesPanel.addEventListener("transitionend", (e) => {
    if (e.propertyName === "height" || e.propertyName === "max-height") {
      updateScrollCue();
      positionErrorCard();
    }
  });

  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && sheetExpanded && NARROW.matches) {
      setSheet(false);
      sheetToggle.focus();
    }
  });

  const onViewportChange = () => {
    syncViewportHeight();
    scheduleScrollCue();
    if (!errorCard.hidden) positionErrorCard();
  };
  window.addEventListener("resize", onViewportChange);
  window.addEventListener("orientationchange", () => window.setTimeout(onViewportChange, 120));
  if (window.visualViewport) {
    window.visualViewport.addEventListener("resize", onViewportChange);
    window.visualViewport.addEventListener("scroll", onViewportChange);
  }
  if (typeof NARROW.addEventListener === "function") {
    NARROW.addEventListener("change", () => {
      if (!NARROW.matches && sheetExpanded) setSheet(false, { immediate: true });
      scheduleScrollCue();
      if (!errorCard.hidden) positionErrorCard();
    });
  } else if (typeof NARROW.addListener === "function") {
    NARROW.addListener(() => {
      if (!NARROW.matches && sheetExpanded) setSheet(false, { immediate: true });
      scheduleScrollCue();
      if (!errorCard.hidden) positionErrorCard();
    });
  }
}

function initUi() {
  syncViewportHeight();
  updateTitle();
  updateTicks();
  updateSummary();
  syncClear();
  updateSheetTimes();
  updateFilterUI();
  placeSearch.value = searchQuery;
  syncSearchInputState();
  copyStatusToSheet();
  setSheet(false, { immediate: true });
  if (map) points.forEach((p, i) => dropMarker(p.lon, p.lat, i + 1));
  syncUrl();
  bindEvents();
  startWorker();
  if (mapInitError) {
    showErrorCard(
      "map",
      "Map couldn’t start",
      `${shortError(mapInitError, 160).replace(/[.\s]+$/, "")}. Roads and places still work; reload to try the map again.`,
      () => { location.reload(); }
    );
  }
}

initUi();
})();
