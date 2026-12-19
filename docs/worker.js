/* blr drive time — classic Web Worker.
 * Loads the compressed road graph, caches the uncompressed bytes in Cache Storage,
 * boots the Go WebAssembly engine, and answers route queries.
 */
"use strict";

const MODEL_URL = "data/model.json";
const GRAPH_URL = "data/graph.bin.gz";
const VENUES_URL = "data/venues.json";
const WASM_EXEC_URL = "wasm_exec.js";
const WASM_URL = "core.wasm";
const INIT_TIMEOUT_MS = 15000;
const PROGRESS_INTERVAL_MS = 70;

let initialized = false;
let fatalSent = false;
let fatalMessage = "";
let runtimeError = null;

function post(message) {
  try {
    self.postMessage(message);
  } catch (e) {
    /* The page may have terminated this worker. */
  }
}

function progress(phase, extra) {
  post(Object.assign({ type: "progress", phase }, extra || {}));
}

function errorText(err) {
  if (!err) return "Unknown error";
  if (typeof err === "string") return err;
  if (err.message) return String(err.message);
  try {
    return String(err);
  } catch (e) {
    return "Unknown error";
  }
}

function fatal(reason) {
  if (fatalSent) return;
  fatalSent = true;
  initialized = false;
  fatalMessage = errorText(reason);
  post({ type: "fatal", error: fatalMessage });
}

async function fetchOrThrow(url, label, options) {
  let res;
  try {
    res = await fetch(url, options);
  } catch (e) {
    throw new Error(label + ": " + errorText(e));
  }
  if (!res.ok) {
    throw new Error(label + ": HTTP " + res.status + ".");
  }
  return res;
}

function isGzip(bytes) {
  return bytes.byteLength >= 2 && bytes[0] === 0x1f && bytes[1] === 0x8b;
}

async function gunzip(bytes) {
  if (typeof DecompressionStream !== "function") {
    throw new Error("This browser cannot decompress the road graph (DecompressionStream is unavailable).");
  }
  try {
    const stream = new Blob([bytes]).stream().pipeThrough(new DecompressionStream("gzip"));
    const buffer = await new Response(stream).arrayBuffer();
    return new Uint8Array(buffer);
  } catch (e) {
    throw new Error("Could not decompress the road graph: " + errorText(e));
  }
}

async function openGraphCache(cacheName) {
  try {
    if (typeof caches === "undefined" || !caches || typeof caches.open !== "function") return null;
    return await caches.open(cacheName);
  } catch (e) {
    /* Private mode, disabled storage, etc. Fall back to the network. */
    return null;
  }
}

async function readGraphResponse(res) {
  const header = Number(res.headers.get("content-length"));
  let total = Number.isFinite(header) && header > 0 ? header : 0;

  if (!res.body || typeof res.body.getReader !== "function") {
    const buffer = await res.arrayBuffer();
    const bytes = new Uint8Array(buffer);
    progress("download-graph", { loaded: bytes.byteLength, total: bytes.byteLength });
    return bytes;
  }

  const reader = res.body.getReader();
  const chunks = [];
  let loaded = 0;
  let lastSent = 0;
  progress("download-graph", { loaded: 0, total });

  for (;;) {
    const step = await reader.read();
    if (step.done) break;
    const value = step.value;
    if (value && value.byteLength) {
      chunks.push(value);
      loaded += value.byteLength;
      const now = Date.now();
      if (now - lastSent >= PROGRESS_INTERVAL_MS) {
        lastSent = now;
        progress("download-graph", { loaded, total });
      }
    }
  }

  const bytes = new Uint8Array(loaded);
  let offset = 0;
  for (let i = 0; i < chunks.length; i++) {
    bytes.set(chunks[i], offset);
    offset += chunks[i].byteLength;
  }
  progress("download-graph", { loaded, total: total || loaded });
  return bytes;
}

async function loadGraphBytes(cacheName) {
  const cache = await openGraphCache(cacheName);
  const cacheKey = new URL(GRAPH_URL, self.location.href).href;

  if (cache) {
    try {
      const hit = await cache.match(cacheKey);
      if (hit && hit.ok) {
        const cached = new Uint8Array(await hit.arrayBuffer());
        if (cached.byteLength > 0) {
          const bytes = isGzip(cached) ? await gunzip(cached) : cached;
          if (bytes.byteLength > 0) {
            progress("download-graph", { loaded: bytes.byteLength, total: bytes.byteLength, cached: true });
            return bytes;
          }
        }
      }
    } catch (e) {
      /* Unreadable cache entry: ignore it and fetch from the network. */
    }
  }

  const res = await fetchOrThrow(GRAPH_URL, "Could not download the road graph");
  let raw;
  try {
    raw = await readGraphResponse(res);
  } catch (e) {
    throw new Error("Could not download the road graph: " + errorText(e));
  }
  if (!raw.byteLength) throw new Error("Road graph download was empty.");

  const bytes = isGzip(raw) ? await gunzip(raw) : raw;
  if (!bytes.byteLength) throw new Error("Road graph was empty after decompression.");

  if (cache) {
    try {
      const version = String(cacheName).replace(/^blr-graph-/, "");
      await cache.put(cacheKey, new Response(bytes, {
        status: 200,
        headers: {
          "Content-Type": "application/octet-stream",
          "Content-Length": String(bytes.byteLength),
          "X-Graph-Version": version,
        },
      }));
    } catch (e) {
      /* Cache quota or storage failure is never fatal. */
    }
  }
  return bytes;
}

async function fetchVenues() {
  const res = await fetchOrThrow(VENUES_URL, "Could not load " + VENUES_URL);
  try {
    return await res.text();
  } catch (e) {
    throw new Error("Could not load " + VENUES_URL + ": " + errorText(e));
  }
}

async function fetchWasm() {
  const res = await fetchOrThrow(WASM_URL, "Could not load " + WASM_URL);
  try {
    return await res.arrayBuffer();
  } catch (e) {
    throw new Error("Could not load " + WASM_URL + ": " + errorText(e));
  }
}

function waitForGlobal(name, deadline) {
  return new Promise((resolve, reject) => {
    (function check() {
      if (typeof self[name] === "function") return resolve(self[name]);
      if (runtimeError) return reject(runtimeError);
      if (Date.now() >= deadline) {
        return reject(new Error("Timed out waiting for " + name + " from core.wasm."));
      }
      setTimeout(check, 25);
    })();
  });
}

async function boot() {
  const modelRes = await fetchOrThrow(MODEL_URL, "Could not load " + MODEL_URL, { cache: "no-cache" });
  let modelText;
  try {
    modelText = await modelRes.text();
  } catch (e) {
    throw new Error("Could not load " + MODEL_URL + ": " + errorText(e));
  }
  let model;
  try {
    model = JSON.parse(modelText);
  } catch (e) {
    throw new Error(MODEL_URL + " is not valid JSON.");
  }
  const graphVersion = model && typeof model.graphVersion === "string" ? model.graphVersion.trim() : "";
  if (!graphVersion) throw new Error(MODEL_URL + " has no graphVersion.");
  const cacheName = "blr-graph-" + graphVersion;

  try {
    importScripts(WASM_EXEC_URL);
  } catch (e) {
    throw new Error("Could not load " + WASM_EXEC_URL + ".");
  }
  if (typeof Go !== "function") throw new Error(WASM_EXEC_URL + " did not define the Go runtime.");

  const [graphBytes, venuesText, wasmBytes] = await Promise.all([
    loadGraphBytes(cacheName),
    fetchVenues(),
    fetchWasm(),
  ]);

  progress("init");

  let go;
  try {
    go = new Go();
  } catch (e) {
    throw new Error("Could not create the Go runtime: " + errorText(e));
  }

  let instance;
  try {
    const result = await WebAssembly.instantiate(wasmBytes, go.importObject);
    instance = result.instance || result;
  } catch (e) {
    throw new Error("WebAssembly init failed: " + errorText(e));
  }

  let runPromise;
  try {
    runPromise = go.run(instance);
  } catch (e) {
    throw new Error("WebAssembly runtime failed to start: " + errorText(e));
  }
  if (runPromise && typeof runPromise.then === "function") {
    runPromise.then(
      () => {
        runtimeError = new Error("WebAssembly runtime stopped unexpectedly.");
        if (initialized) fatal(runtimeError.message);
      },
      (e) => {
        runtimeError = new Error("WebAssembly runtime failed: " + errorText(e));
        if (initialized) fatal(runtimeError.message);
      }
    );
  }

  const deadline = Date.now() + INIT_TIMEOUT_MS;
  await Promise.all([
    waitForGlobal("blrInit", deadline),
    waitForGlobal("blrQuery", deadline),
  ]);

  let initRaw;
  try {
    initRaw = self.blrInit(graphBytes, modelText, venuesText);
  } catch (e) {
    throw new Error("Road graph init failed: " + errorText(e));
  }
  let init;
  try {
    init = typeof initRaw === "string" ? JSON.parse(initRaw) : initRaw;
  } catch (e) {
    throw new Error("Road graph init returned invalid JSON.");
  }
  if (!init || init.ok !== true) {
    throw new Error("Road graph init failed: " + (init && init.error ? String(init.error) : "unknown error"));
  }

  const nodes = Number(init.nodes);
  const edges = Number(init.edges);
  initialized = true;
  post({
    type: "ready",
    nodes: Number.isFinite(nodes) ? nodes : 0,
    edges: Number.isFinite(edges) ? edges : 0,
  });
}

function reply(id, ok, payload) {
  post(Object.assign({ id, ok }, payload || {}));
}

function handleQuery(msg) {
  const id = msg.id;
  if (!initialized) {
    reply(id, false, { error: fatalMessage || "Road graph is not ready yet." });
    return;
  }

  const points = msg.points;
  if (!Array.isArray(points) || points.length < 1 || points.length > 5) {
    reply(id, false, { error: "Expected 1 to 5 points." });
    return;
  }
  for (let i = 0; i < points.length; i++) {
    const p = points[i];
    if (!Array.isArray(p) || p.length !== 2 || !Number.isFinite(p[0]) || !Number.isFinite(p[1])) {
      reply(id, false, { error: "Each point must be [lat, lon]." });
      return;
    }
  }

  const minutes = Number(msg.minutes);
  if (!Number.isFinite(minutes) || minutes < 1 || minutes > 120) {
    reply(id, false, { error: "Minutes must be between 1 and 120." });
    return;
  }

  let raw;
  try {
    raw = self.blrQuery(JSON.stringify(points), minutes);
  } catch (e) {
    reply(id, false, { error: "Query failed: " + errorText(e) });
    return;
  }

  let parsed;
  try {
    parsed = typeof raw === "string" ? JSON.parse(raw) : raw;
  } catch (e) {
    reply(id, false, { error: "Query returned invalid JSON." });
    return;
  }
  if (!parsed || typeof parsed !== "object") {
    reply(id, false, { error: "Query returned an empty reply." });
    return;
  }
  if (parsed.ok !== true) {
    reply(id, false, { error: parsed.error ? String(parsed.error) : "Query failed." });
    return;
  }

  const result = parsed.result || (Array.isArray(parsed.features) && parsed.meta ? parsed : null);
  if (!result || typeof result !== "object") {
    reply(id, false, { error: "Query returned no result." });
    return;
  }

  reply(id, true, {
    result: {
      features: Array.isArray(result.features) ? result.features : [],
      places: Array.isArray(result.places) ? result.places : [],
      meta: result.meta && typeof result.meta === "object" ? result.meta : {},
    },
  });
}

self.addEventListener("message", (event) => {
  const msg = event.data;
  if (!msg || typeof msg !== "object" || msg.type !== "query") return;
  try {
    handleQuery(msg);
  } catch (e) {
    reply(msg.id, false, { error: errorText(e) });
  }
});

boot().catch((e) => fatal(e));
