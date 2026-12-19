#!/usr/bin/env node
/* Node CommonJS smoke test for the real browser wasm path:
 *   docs/wasm_exec.js + docs/core.wasm
 * with docs/data/graph.bin.gz (gunzipped), docs/data/model.json and
 * docs/data/venues.json. Calls blrInit, then the S1 blrQuery, checks counts
 * against docs/data/parity.json, and prints WASM SMOKE PASS.
 */
"use strict";

const fs = require("fs");
const path = require("path");
const zlib = require("zlib");

const ROOT = path.resolve(__dirname, "..");
const DOCS = path.join(ROOT, "docs");

function fail(message) {
  console.error("WASM SMOKE FAIL: " + message);
  process.exit(1);
}

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

async function main() {
  const wasmExecPath = path.join(DOCS, "wasm_exec.js");
  const wasmPath = path.join(DOCS, "core.wasm");
  const graphPath = path.join(DOCS, "data", "graph.bin.gz");
  const modelPath = path.join(DOCS, "data", "model.json");
  const venuesPath = path.join(DOCS, "data", "venues.json");
  const parityPath = path.join(DOCS, "data", "parity.json");

  for (const p of [wasmExecPath, wasmPath, graphPath, modelPath, venuesPath]) {
    if (!fs.existsSync(p)) {
      throw new Error("missing " + path.relative(ROOT, p) + " (run `go run ./cmd/buildsite` first)");
    }
  }

  // Load the Go toolchain's wasm_exec.js; it defines globalThis.Go.
  require(wasmExecPath);
  if (typeof globalThis.Go !== "function") {
    throw new Error("wasm_exec.js did not define globalThis.Go");
  }

  const go = new globalThis.Go();
  const wasmBytes = fs.readFileSync(wasmPath);
  const instantiated = await WebAssembly.instantiate(wasmBytes, go.importObject);
  const instance = instantiated.instance || instantiated;

  let runtimeStopped = null;
  const runPromise = go.run(instance);
  if (runPromise && typeof runPromise.then === "function") {
    runPromise.then(
      () => {
        runtimeStopped = "Go wasm runtime exited unexpectedly";
      },
      (err) => {
        runtimeStopped = "Go wasm runtime failed: " + (err && err.message ? err.message : String(err));
      }
    );
  }

  // blrInit/blrQuery are registered synchronously by Go main before it blocks.
  const deadline = Date.now() + 15000;
  while (typeof globalThis.blrInit !== "function" || typeof globalThis.blrQuery !== "function") {
    if (runtimeStopped) throw new Error(runtimeStopped);
    if (Date.now() >= deadline) {
      throw new Error("timed out waiting for blrInit/blrQuery from core.wasm");
    }
    await sleep(10);
  }

  const gz = fs.readFileSync(graphPath);
  if (gz.length < 2 || gz[0] !== 0x1f || gz[1] !== 0x8b) {
    throw new Error("docs/data/graph.bin.gz does not start with gzip magic 1f 8b");
  }
  const graphRaw = zlib.gunzipSync(gz);
  const graphBytes = new Uint8Array(graphRaw); // copy into a plain Uint8Array
  const modelText = fs.readFileSync(modelPath, "utf8");
  const venuesText = fs.readFileSync(venuesPath, "utf8");

  const tInit = Date.now();
  const initRaw = globalThis.blrInit(graphBytes, modelText, venuesText);
  const initMs = Date.now() - tInit;
  if (typeof initRaw !== "string") throw new Error("blrInit did not return a JSON string");
  let init;
  try {
    init = JSON.parse(initRaw);
  } catch (e) {
    throw new Error("blrInit returned invalid JSON: " + initRaw.slice(0, 300));
  }
  console.log(
    "blrInit: " +
      JSON.stringify({ ok: init.ok, nodes: init.nodes, edges: init.edges }) +
      ` (${initMs} ms, graph ${graphRaw.length} B gunzipped from ${gz.length} B)`
  );
  if (!init || init.ok !== true) {
    throw new Error("blrInit failed: " + (init && init.error ? init.error : "unknown error"));
  }
  if (init.nodes !== 313458 || init.edges !== 771623) {
    throw new Error(`unexpected graph counts: nodes=${init.nodes} edges=${init.edges}, want 313458/771623`);
  }

  // Fixed S1 scenario: MG Road, 20 minutes.
  const points = [[12.9757, 77.6065]];
  const minutes = 20;
  const tQuery = Date.now();
  const queryRaw = globalThis.blrQuery(JSON.stringify(points), minutes);
  const queryMs = Date.now() - tQuery;
  if (typeof queryRaw !== "string") throw new Error("blrQuery did not return a JSON string");
  let reply;
  try {
    reply = JSON.parse(queryRaw);
  } catch (e) {
    throw new Error("blrQuery returned invalid JSON: " + queryRaw.slice(0, 300));
  }
  if (!reply || reply.ok !== true) {
    throw new Error("blrQuery failed: " + (reply && reply.error ? reply.error : "unknown error"));
  }
  const result = reply.result || {};
  const features = Array.isArray(result.features) ? result.features : [];
  const places = Array.isArray(result.places) ? result.places : [];
  const meta = result.meta && typeof result.meta === "object" ? result.meta : null;
  if (!meta) throw new Error("blrQuery result has no meta");
  if (features.length <= 0) throw new Error("S1 returned no features");
  if (places.length <= 0) throw new Error("S1 returned no places");
  if (meta.edges !== features.length) {
    throw new Error(`meta.edges ${meta.edges} != features.length ${features.length}`);
  }
  if (meta.places !== places.length) {
    throw new Error(`meta.places ${meta.places} != places.length ${places.length}`);
  }
  if (typeof meta.worst_min !== "number" || !Number.isFinite(meta.worst_min)) {
    throw new Error("meta.worst_min is missing or not finite");
  }
  if (typeof meta.snap_m !== "number" || !Number.isFinite(meta.snap_m)) {
    throw new Error("meta.snap_m is missing or not finite");
  }

  console.log(
    `S1 query: features=${features.length} edges=${meta.edges} places=${places.length} ` +
      `meta.places=${meta.places} worst_min=${meta.worst_min} snap_m=${meta.snap_m} ` +
      `nodes=${meta.nodes} (${queryMs} ms)`
  );

  // Cross-check the wasm result against native docs/data/parity.json S1.
  if (fs.existsSync(parityPath)) {
    const parity = JSON.parse(fs.readFileSync(parityPath, "utf8"));
    const p = parity && parity.S1;
    if (!p) throw new Error("docs/data/parity.json has no S1 entry");
    if (features.length !== p.features || meta.edges !== p.edges || places.length !== p.places) {
      throw new Error(
        `wasm S1 differs from native parity: features ${features.length}/${p.features}, ` +
          `edges ${meta.edges}/${p.edges}, places ${places.length}/${p.places}`
      );
    }
    if (Math.abs(meta.worst_min - p.worst_min) > 0.1 + 1e-9) {
      throw new Error(`wasm S1 worst_min ${meta.worst_min} differs from native ${p.worst_min}`);
    }
    console.log(`S1 parity: edges=${p.edges} worst_min=${p.worst_min} places=${p.places} match docs/data/parity.json`);
  }

  console.log("WASM SMOKE PASS");
  process.stdout.write("", () => process.exit(0));
}

main().catch((err) => {
  console.error("WASM SMOKE FAIL: " + (err && err.stack ? err.stack : String(err)));
  process.exit(1);
});
