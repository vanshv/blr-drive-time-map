# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

People in Bengaluru planning where to go or meet — a single person checking what is inside a drive time, or a small group of friends (up to 5 start points) choosing a spot everyone can reach. *(Inferred from the project brief and current app; confirm if this drifts.)*

## Product Purpose

Show which roads and places are reachable within a chosen drive time (10–60 minutes) from one point or from every point in a group of up to five. Success: someone can pick a start point (or several) and quickly see the shared reachable area and a usable list of restaurants, restobars, bars and pubs inside it.

## Positioning

Personal Bengaluru drive-time tool: one road-network search from each start point, with the overlap for groups, paired with local venues from OpenStreetMap. Not a general navigation app; the group-overlap reach area is the core.

## Operating Context

- Static site in `docs/` (built by `go run ./cmd/buildsite` and published to GitHub Pages from `main` → `/docs`), plus the query core (a Go package compiled to WebAssembly) served at `https://vanshv.github.io/blr-drive-time-map/`.
- Layout: desktop card + map + places panel; mobile bottom sheet. Runs fully in the browser after first load; graph and venues are static files.
- Users click the map to add up to five numbered start points, pick 10–60 minutes, or pick presets (MG Road, Whitefield, AECS Layout, Green Glen Layout, Electronic City, Airport, Koramangala).
- Right-click or Clear removes all start points.
- Venue list filters: All, Restaurants, Restobars, Bars, Pubs.

## Capabilities and Constraints

- Road graph is the OSM car network for Bengaluru (`data/release/graph.bin.gz`, built by `go run ./cmd/buildgraph` and gzipped by `go run ./cmd/buildsite` from the OSM source graph); the Go query core (`core/query`) returns the intersection of reachable roads for 1-5 points plus reachable venues, natively and in the browser via WebAssembly.
- Venue data: `data/places_osm.json` pulled from OpenStreetMap via Overpass (ODbL). 3,807 named places; no ratings at launch by decision.
- Google Places ratings are not used: their terms limit caching (place ID only is storable; lat/lon max 30 days) and forbid Places API content with a non-Google map.
- Single-page static HTML/CSS/JS (`web/index.html`) with a local MapLibre style (`web/style.json`).
- Start points, time limit and venue category filter are stored in the URL query.

## Evidence on Hand

- Reachability data and map boundary files in `web/` and `data/`.
- Venue source file `data/places_osm.json`.
- Project handoff notes in `~/Documents/handoff-bmr-reach-bmtc-spike-2026-12-11.md`.

## Product Principles

- Honest driving-time estimates over false precision.
- The group overlap is the hero when multiple points exist.
- Plain language, no invented ratings or claims.
- Fast local feedback for every click.
