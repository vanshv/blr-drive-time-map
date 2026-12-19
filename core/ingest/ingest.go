// Package ingest reads the raw BMTC bus-ping archives, salvages every intact
// gzip member (the daily files can contain corrupt or truncated members),
// keeps and de-duplicates the usable JSON rows, and writes a clean pings file
// plus a JSON report.
//
// The salvage logic follows the v1 probe script that was removed in T09.
package ingest

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// gzipMagic is the three-byte prefix every gzip member starts with (ID1, ID2,
// compression method 8 = deflate). Like the v1 probe we match all three
// bytes so plain padding is not mistaken for a member start.
var gzipMagic = []byte{0x1f, 0x8b, 0x08}

var newline = []byte{'\n'}

// FileReport is the per-input-file section of the ingest report.
type FileReport struct {
	File         string  `json:"file"`
	Members      int     `json:"members"`
	Rows         int     `json:"rows"`
	Unique       int     `json:"unique"`
	SkippedBytes int64   `json:"skipped_bytes"`
	First        *string `json:"first"`
	Last         *string `json:"last"`
}

// Report is written to data/ingest_report.json.
type Report struct {
	InputFiles  int          `json:"input_files"`
	TotalRows   int          `json:"total_rows"`
	TotalUnique int          `json:"total_unique"`
	Vehicles    int          `json:"vehicles"`
	Files       []FileReport `json:"files"`
}

// row is one unique ping kept for the clean output.
type row struct {
	raw       []byte // original JSON object, without line terminator
	vehicle   string
	fetchedAt string
	key       string // canonical de-duplication key
}

// rawFields mirrors the JSON fields used for filtering and de-duplication.
// Missing fields and JSON null both stay as a nil or "null" RawMessage.
type rawFields struct {
	FetchedAt json.RawMessage `json:"fetched_at"`
	RouteNo   json.RawMessage `json:"route_no"`
	Direction json.RawMessage `json:"direction"`
	VehicleNo json.RawMessage `json:"vehicle_no"`
	Lat       json.RawMessage `json:"lat"`
	Lon       json.RawMessage `json:"lon"`
	GpsTime   json.RawMessage `json:"gps_time"`
}

// Run ingests every *.jsonl.gz file in rawDir and writes the clean pings to
// pingsPath and the report to reportPath. Rows are de-duplicated globally
// across files (first occurrence in sorted file order wins) and emitted
// ordered by vehicle, then fetched_at.
func Run(rawDir, pingsPath, reportPath string) (*Report, error) {
	names, err := listRawFiles(rawDir)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no *.jsonl.gz files in %s", rawDir)
	}

	seen := make(map[string]struct{}, 1<<18)
	vehicles := make(map[string]struct{}, 1024)
	rows := make([]row, 0, 1<<18)
	rep := &Report{
		InputFiles: len(names),
		Files:      make([]FileReport, 0, len(names)),
	}

	for _, name := range names {
		fr, err := processFile(filepath.Join(rawDir, name), seen, vehicles, &rows)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		rep.TotalRows += fr.Rows
		rep.TotalUnique += fr.Unique
		rep.Files = append(rep.Files, fr)
	}
	rep.Vehicles = len(vehicles)

	// Deterministic total order: vehicle, then fetched_at, then the canonical
	// de-duplication key, then the raw line as a final tie-break.
	sort.Slice(rows, func(i, j int) bool {
		a, b := &rows[i], &rows[j]
		if a.vehicle != b.vehicle {
			return a.vehicle < b.vehicle
		}
		if a.fetchedAt != b.fetchedAt {
			return a.fetchedAt < b.fetchedAt
		}
		if a.key != b.key {
			return a.key < b.key
		}
		return bytes.Compare(a.raw, b.raw) < 0
	})

	if err := writePings(pingsPath, rows); err != nil {
		return nil, fmt.Errorf("write %s: %w", pingsPath, err)
	}
	if err := writeReport(reportPath, rep); err != nil {
		return nil, fmt.Errorf("write %s: %w", reportPath, err)
	}
	return rep, nil
}

// listRawFiles returns the sorted basenames of the *.jsonl.gz files in rawDir.
func listRawFiles(rawDir string) ([]string, error) {
	entries, err := os.ReadDir(rawDir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.HasSuffix(e.Name(), ".jsonl.gz") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// processFile salvages one raw file and appends its new unique rows to rows.
func processFile(path string, seen map[string]struct{}, vehicles map[string]struct{}, rows *[]row) (FileReport, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return FileReport{}, err
	}
	fr := FileReport{File: filepath.Base(path)}
	members, skipped := scanMembers(data, func(payload []byte) {
		for _, line := range bytes.Split(payload, []byte{'\n'}) {
			line = bytes.TrimSpace(line)
			if len(line) == 0 {
				continue
			}
			recordLine(line, &fr, seen, vehicles, rows)
		}
	})
	fr.Members = members
	fr.SkippedBytes = skipped
	return fr, nil
}

// recordLine filters one JSON line and, if it is a new unique ping, appends it.
func recordLine(line []byte, fr *FileReport, seen map[string]struct{}, vehicles map[string]struct{}, rows *[]row) {
	var f rawFields
	if err := json.Unmarshal(line, &f); err != nil {
		return
	}
	// Keep rows with vehicle_no, lat, lon (as in the v1 probe) and
	// fetched_at, which the clean-output contract requires on every line.
	vehicle, ok := stringValue(f.VehicleNo)
	if !ok {
		return
	}
	fetchedAt, ok := stringValue(f.FetchedAt)
	if !ok {
		return
	}
	if _, ok := floatValue(f.Lat); !ok {
		return
	}
	if _, ok := floatValue(f.Lon); !ok {
		return
	}

	fr.Rows++

	key := dedupeKey(f)
	if _, dup := seen[key]; dup {
		return
	}
	seen[key] = struct{}{}
	fr.Unique++
	vehicles[vehicle] = struct{}{}

	// Copy: payload buffers are large and must not be retained per line.
	raw := append([]byte(nil), line...)
	*rows = append(*rows, row{raw: raw, vehicle: vehicle, fetchedAt: fetchedAt, key: key})

	if fr.First == nil || fetchedAt < *fr.First {
		v := fetchedAt
		fr.First = &v
	}
	if fr.Last == nil || fetchedAt > *fr.Last {
		v := fetchedAt
		fr.Last = &v
	}
}

// stringValue returns the string value of raw, or false if raw is absent,
// null, or not a JSON string.
func stringValue(raw json.RawMessage) (string, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '"' {
		return "", false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false
	}
	return s, true
}

// floatValue returns the finite numeric value of raw, or false if raw is
// absent, null, or not a JSON number.
func floatValue(raw json.RawMessage) (float64, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return 0, false
	}
	if c := raw[0]; c != '-' && (c < '0' || c > '9') {
		return 0, false
	}
	var v float64
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0, false
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

// dedupeKey builds a canonical key for
// (fetched_at, route_no, direction, vehicle_no, lat, lon, gps_time).
// JSON strings, numbers, booleans, null, and absent fields are tagged so
// values of different types cannot collide; numbers are compared by float64
// value, so 12 and 12.0 de-duplicate as they do in Python.
func dedupeKey(f rawFields) string {
	var sb strings.Builder
	sb.Grow(160)
	appendCanonical(&sb, f.FetchedAt)
	appendCanonical(&sb, f.RouteNo)
	appendCanonical(&sb, f.Direction)
	appendCanonical(&sb, f.VehicleNo)
	appendCanonical(&sb, f.Lat)
	appendCanonical(&sb, f.Lon)
	appendCanonical(&sb, f.GpsTime)
	return sb.String()
}

func appendCanonical(sb *strings.Builder, raw json.RawMessage) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		// Python's dict.get returns None for both absent and null.
		sb.WriteString("z;")
		return
	}
	switch raw[0] {
	case '"':
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			sb.WriteString("s")
			appendSized(sb, s)
			return
		}
	case 't', 'f':
		switch string(raw) {
		case "true":
			sb.WriteString("b1;")
			return
		case "false":
			sb.WriteString("b0;")
			return
		}
	default:
		var v float64
		if err := json.Unmarshal(raw, &v); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
			if v == 0 {
				v = 0 // fold -0 into 0
			}
			sb.WriteString("n")
			appendSized(sb, strconv.FormatFloat(v, 'g', -1, 64))
			return
		}
	}
	// Objects, arrays, or anything unexpected: compare raw JSON text.
	sb.WriteString("j")
	appendSized(sb, string(raw))
}

// appendSized writes a length-prefixed value so adjacent fields cannot run
// together regardless of their contents.
func appendSized(sb *strings.Builder, s string) {
	sb.WriteString(strconv.Itoa(len(s)))
	sb.WriteByte(':')
	sb.WriteString(s)
	sb.WriteByte(';')
}

// scanMembers calls fn with the decompressed payload of every intact gzip
// member in data, in file order. It returns the number of intact members and
// the number of bytes that did not belong to any intact member: corrupt
// regions before, between, or after members, including a truncated tail.
//
// Like the v1 probe, it finds the next gzip magic, tries to decode one
// member there, and on failure skips a single byte and searches again.
func scanMembers(data []byte, fn func(payload []byte)) (members int, skipped int64) {
	pos := 0
	for pos < len(data) {
		i := bytes.Index(data[pos:], gzipMagic)
		if i < 0 {
			skipped += int64(len(data) - pos)
			break
		}
		i += pos
		skipped += int64(i - pos)
		payload, consumed, ok := readMember(data[i:])
		if !ok || consumed <= 0 {
			// Not a real member start (could be the magic bytes inside a
			// corrupt region). Skip one byte and look for the next member.
			// consumed <= 0 cannot happen for a valid gzip member, but
			// guard against a non-advancing loop.
			skipped++
			pos = i + 1
			continue
		}
		members++
		fn(payload)
		pos = i + consumed
	}
	return members, skipped
}

// readMember decodes exactly one gzip member from the start of data. On
// success it returns the decompressed payload and the number of compressed
// bytes the member occupied. bytes.Reader implements io.ByteReader, so with
// Multistream(false) the gzip reader stops at the member boundary without
// reading ahead into the next member.
func readMember(data []byte) (payload []byte, consumed int, ok bool) {
	br := bytes.NewReader(data)
	zr, err := gzip.NewReader(br)
	if err != nil {
		return nil, 0, false
	}
	zr.Multistream(false)
	payload, err = io.ReadAll(zr)
	if cerr := zr.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, 0, false
	}
	return payload, len(data) - br.Len(), true
}

// writePings writes rows as one JSON object per LF-terminated line in a
// gzip file with a fixed header, so identical input gives identical bytes.
func writePings(path string, rows []row) error {
	return writeFileAtomic(path, func(w io.Writer) error {
		buf := bufio.NewWriterSize(w, 64<<10)
		zw := gzip.NewWriter(buf)
		// Header defaults are already deterministic; set them explicitly.
		zw.Header.ModTime = time.Time{}
		zw.Header.OS = 255
		for i := range rows {
			if _, err := zw.Write(rows[i].raw); err != nil {
				return err
			}
			if _, err := zw.Write(newline); err != nil {
				return err
			}
		}
		if err := zw.Close(); err != nil {
			return err
		}
		return buf.Flush()
	})
}

func writeReport(path string, rep *Report) error {
	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(path, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// writeFileAtomic writes via a temporary file in the destination directory and
// renames it into place, so readers never see a half-written output file.
func writeFileAtomic(path string, write func(w io.Writer) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	renamed := false
	defer func() {
		if !renamed {
			os.Remove(tmpName)
		}
	}()
	if err := write(tmp); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	renamed = true
	return nil
}
