package ingest

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	rowA = `{"fetched_at":"2026-01-02T10:00:00+05:30","route_id":1,"route_no":"500-D","direction":"up","vehicle_no":"V1","lat":12.5,"lon":77.5,"heading":90,"gps_time":"02-01-2026 10:00:00"}`
	rowB = `{"fetched_at":"2026-01-02T09:30:00+05:30","route_id":2,"route_no":"500-D","direction":"down","vehicle_no":"V2","lat":12.6,"lon":77.6,"heading":91,"gps_time":"02-01-2026 09:30:00"}`
	rowC = `{"fetched_at":"2026-01-02T09:00:00+05:30","route_id":3,"route_no":"201","direction":"up","vehicle_no":"V1","lat":12.7,"lon":77.7,"heading":92,"gps_time":"02-01-2026 09:00:00"}`
	rowD = `{"fetched_at":"2026-01-02T08:00:00+05:30","route_id":4,"route_no":"201","direction":"down","vehicle_no":"V3","lat":12.8,"lon":77.8,"heading":93,"gps_time":"02-01-2026 08:00:00"}`

	rowMissingLat  = `{"fetched_at":"2026-01-02T10:00:00+05:30","route_no":"1","direction":"up","vehicle_no":"V9","lon":77.5,"gps_time":"x"}`
	rowNoFetchedAt = `{"route_no":"1","direction":"up","vehicle_no":"V8","lat":12.5,"lon":77.5,"gps_time":"x"}`

	garbageBetween  = "this is not gzip data"
	garbageTrailing = "trailing-garbage-probes-py-would-not-count"
)

func gzMember(t *testing.T, s string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write([]byte(s)); err != nil {
		t.Fatalf("gzip write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

func gunzipFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("open gzip %s: %v", path, err)
	}
	defer zr.Close()
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("gunzip %s: %v", path, err)
	}
	return out
}

// writeFixture builds a two-file raw directory with:
//   - CRLF lines and a numeric variant duplicate (12.5 vs 12.50),
//   - a corrupt region between two intact members,
//   - a truncated trailing member,
//   - filtered rows (missing lat, missing fetched_at) and a non-JSON line,
//   - a cross-file duplicate and trailing garbage after the last member.
func writeFixture(t *testing.T) (rawDir string, skipped1, skipped2 int64) {
	t.Helper()
	rawDir = t.TempDir()

	rowA2 := strings.Replace(rowA, `"lat":12.5`, `"lat":12.50`, 1)
	member1 := gzMember(t, strings.Join([]string{rowA, rowA2, "not json at all", rowMissingLat, "", rowB}, "\r\n")+"\r\n")
	member2 := gzMember(t, rowC+"\n"+rowNoFetchedAt+"\n")
	truncated := gzMember(t, rowD+"\n")
	truncated = truncated[:len(truncated)-5]

	file1 := bytes.Join([][]byte{member1, []byte(garbageBetween), member2, truncated}, nil)
	file2 := bytes.Join([][]byte{gzMember(t, rowA+"\n"+rowD+"\n"), []byte(garbageTrailing)}, nil)

	if err := os.WriteFile(filepath.Join(rawDir, "2026-01-01.jsonl.gz"), file1, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rawDir, "2026-01-02.jsonl.gz"), file2, 0o644); err != nil {
		t.Fatal(err)
	}
	return rawDir, int64(len(garbageBetween) + len(truncated)), int64(len(garbageTrailing))
}

func TestRunSalvageDedupeOrder(t *testing.T) {
	rawDir, skipped1, skipped2 := writeFixture(t)
	outDir := t.TempDir()
	pingsPath := filepath.Join(outDir, "pings.jsonl.gz")
	reportPath := filepath.Join(outDir, "ingest_report.json")

	rep, err := Run(rawDir, pingsPath, reportPath)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if rep.InputFiles != 2 || rep.TotalRows != 6 || rep.TotalUnique != 4 || rep.Vehicles != 3 {
		t.Errorf("totals = files %d rows %d unique %d vehicles %d; want 2, 6, 4, 3",
			rep.InputFiles, rep.TotalRows, rep.TotalUnique, rep.Vehicles)
	}
	if len(rep.Files) != 2 {
		t.Fatalf("len(Files) = %d, want 2", len(rep.Files))
	}

	f1 := rep.Files[0]
	if f1.File != "2026-01-01.jsonl.gz" || f1.Members != 2 || f1.Rows != 4 || f1.Unique != 3 || f1.SkippedBytes != skipped1 {
		t.Errorf("file1 = %+v; want file 2026-01-01.jsonl.gz members 2 rows 4 unique 3 skipped %d", f1, skipped1)
	}
	if f1.First == nil || *f1.First != "2026-01-02T09:00:00+05:30" {
		t.Errorf("file1 First = %s; want 2026-01-02T09:00:00+05:30", deref(f1.First))
	}
	if f1.Last == nil || *f1.Last != "2026-01-02T10:00:00+05:30" {
		t.Errorf("file1 Last = %s; want 2026-01-02T10:00:00+05:30", deref(f1.Last))
	}

	f2 := rep.Files[1]
	if f2.File != "2026-01-02.jsonl.gz" || f2.Members != 1 || f2.Rows != 2 || f2.Unique != 1 || f2.SkippedBytes != skipped2 {
		t.Errorf("file2 = %+v; want file 2026-01-02.jsonl.gz members 1 rows 2 unique 1 skipped %d", f2, skipped2)
	}
	if f2.First == nil || *f2.First != "2026-01-02T08:00:00+05:30" {
		t.Errorf("file2 First = %s; want 2026-01-02T08:00:00+05:30", deref(f2.First))
	}
	if f2.Last == nil || *f2.Last != "2026-01-02T08:00:00+05:30" {
		t.Errorf("file2 Last = %s; want 2026-01-02T08:00:00+05:30", deref(f2.Last))
	}

	// The report on disk must carry the documented shape and round-trip.
	reportBytes, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(reportBytes, &doc); err != nil {
		t.Fatalf("report is not a JSON object: %v", err)
	}
	for _, k := range []string{"input_files", "total_rows", "total_unique", "vehicles", "files"} {
		if _, ok := doc[k]; !ok {
			t.Errorf("report missing top-level key %q", k)
		}
	}
	var fileDocs []map[string]json.RawMessage
	if err := json.Unmarshal(doc["files"], &fileDocs); err != nil || len(fileDocs) != 2 {
		t.Fatalf("report files: err=%v len=%d; want 2 objects", err, len(fileDocs))
	}
	for _, k := range []string{"file", "members", "rows", "unique", "skipped_bytes", "first", "last"} {
		if _, ok := fileDocs[0][k]; !ok {
			t.Errorf("report files[0] missing key %q", k)
		}
	}
	var roundTrip Report
	if err := json.Unmarshal(reportBytes, &roundTrip); err != nil {
		t.Fatalf("report does not decode into Report: %v", err)
	}
	if !reflect.DeepEqual(&roundTrip, rep) {
		t.Errorf("report on disk differs from returned report")
	}

	// Clean pings: exact payload (order, dedupe, LF endings, raw JSON
	// preserved), and every line parses with the required fields.
	got := string(gunzipFile(t, pingsPath))
	want := strings.Join([]string{rowC, rowA, rowB, rowD}, "\n") + "\n"
	if got != want {
		t.Errorf("pings payload mismatch\n got:\n%s\nwant:\n%s", got, want)
	}
	for i, line := range strings.Split(strings.TrimSuffix(got, "\n"), "\n") {
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Errorf("line %d is not valid JSON: %v", i+1, err)
			continue
		}
		for _, k := range []string{"vehicle_no", "lat", "lon", "fetched_at"} {
			if _, ok := m[k]; !ok {
				t.Errorf("line %d missing required field %q", i+1, k)
			}
		}
	}
}

func TestIdempotentBytes(t *testing.T) {
	rawDir, _, _ := writeFixture(t)
	outA, outB := t.TempDir(), t.TempDir()
	for _, out := range []string{outA, outB} {
		if _, err := Run(rawDir, filepath.Join(out, "pings.jsonl.gz"), filepath.Join(out, "ingest_report.json")); err != nil {
			t.Fatalf("Run(%s): %v", out, err)
		}
	}
	for _, name := range []string{"pings.jsonl.gz", "ingest_report.json"} {
		a, err := os.ReadFile(filepath.Join(outA, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		b, err := os.ReadFile(filepath.Join(outB, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("%s differs between two runs (%d vs %d bytes)", name, len(a), len(b))
		}
	}
}

func TestNoValidMembers(t *testing.T) {
	rawDir := t.TempDir()
	junk := "junk-without-gzip-magic"
	if err := os.WriteFile(filepath.Join(rawDir, "2026-01-03.jsonl.gz"), []byte(junk), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := t.TempDir()
	pingsPath := filepath.Join(outDir, "pings.jsonl.gz")
	reportPath := filepath.Join(outDir, "ingest_report.json")

	rep, err := Run(rawDir, pingsPath, reportPath)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.InputFiles != 1 || rep.TotalRows != 0 || rep.TotalUnique != 0 || rep.Vehicles != 0 {
		t.Errorf("totals = files %d rows %d unique %d vehicles %d; want 1, 0, 0, 0",
			rep.InputFiles, rep.TotalRows, rep.TotalUnique, rep.Vehicles)
	}
	f := rep.Files[0]
	if f.Members != 0 || f.Rows != 0 || f.Unique != 0 || f.SkippedBytes != int64(len(junk)) {
		t.Errorf("file = %+v; want members 0 rows 0 unique 0 skipped %d", f, len(junk))
	}
	if f.First != nil || f.Last != nil {
		t.Errorf("first/last = %s/%s; want nil/nil", deref(f.First), deref(f.Last))
	}
	if got := gunzipFile(t, pingsPath); len(got) != 0 {
		t.Errorf("clean pings payload = %q; want empty", got)
	}

	reportBytes, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	var doc struct {
		Files []map[string]json.RawMessage `json:"files"`
	}
	if err := json.Unmarshal(reportBytes, &doc); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if len(doc.Files) != 1 {
		t.Fatalf("len(files) = %d; want 1", len(doc.Files))
	}
	for _, k := range []string{"first", "last"} {
		v, ok := doc.Files[0][k]
		if !ok || string(v) != "null" {
			t.Errorf("files[0].%s = %s, present=%v; want explicit null", k, v, ok)
		}
	}
}

func TestRunEmptyRawDirFails(t *testing.T) {
	_, err := Run(t.TempDir(),
		filepath.Join(t.TempDir(), "pings.jsonl.gz"),
		filepath.Join(t.TempDir(), "ingest_report.json"))
	if err == nil {
		t.Fatal("Run on a directory with no raw files: got nil error, want error")
	}
}

func deref(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}
