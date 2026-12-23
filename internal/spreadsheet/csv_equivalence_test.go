package spreadsheet

// Formal check: the CSV import fast path reads every file the way the
// standard library does.
//
// Property: for every byte string data, parseCSV(data) returns the same
// rows, the same row errors and the same fatal error as the reference
// pipeline: encoding/csv (FieldsPerRecord -1, TrimLeadingSpace, the
// delimiter sniffed from the first line), its records numbered with the
// blank lines between them, fed to a table. It must hold on the serial
// path and on the parallel path for any worker count.
//
// Two checks share one oracle (referenceImportCSV) and one comparison
// (diffImport):
//
//   - TestImportCSVMatchesStdlibBounded runs EVERY input up to a length
//     bound, built from a small alphabet that covers each byte class the
//     fast path branches on, behind each header in csvEquivHeaders, in
//     serial mode and in parallel mode at 2, 3 and 4 workers. The bound
//     is CSV_EQUIV_MAX_LEN (default 4, so `go test ./...` stays fast).
//   - FuzzImportCSVMatchesStdlib searches beyond the bound with Go's
//     coverage-guided fuzzer over arbitrary bytes.
//
// The verify skill .agents/skills/verify-csv-import/SKILL.md says how to
// run both and how to read a failure.

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// referenceImportCSV is the oracle: the import pipeline with no fast
// path at all. The BOM trim and the delimiter sniff repeat the rule in
// parseCSV (count ';' against ',' in the first line); everything else is
// encoding/csv and the table every format shares.
func referenceImportCSV(data []byte) ([]Row, []RowError, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	delim := ','
	if first, _, _ := bytes.Cut(data, []byte("\n")); bytes.Count(first, []byte(";")) > bytes.Count(first, []byte(",")) {
		delim = ';'
	}
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	reader.Comma = delim
	var (
		records [][]string
		numbers []int64
		number  int64
		offset  int64
	)
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, csvError(err)
		}
		// The record starts on startLine, and the lines after the last
		// record up to there were blank.
		startLine, _ := reader.FieldPos(0)
		nextLine := 1 + bytes.Count(data[:offset], []byte("\n"))
		number += 1 + int64(startLine-nextLine)
		offset = reader.InputOffset()
		records, numbers = append(records, record), append(numbers, number)
	}
	rows := newTable(0)
	for i, record := range records {
		var cells []cell
		for _, text := range record {
			cells = append(cells, cell{text: text})
		}
		if err := rows.feed(numbers[i], cells); err != nil {
			return nil, nil, err
		}
	}
	return rows.finish()
}

// csvImportMode is one way parseCSV can run: serial, or split
// into parallel line ranges at a worker count.
type csvImportMode struct {
	name    string
	workers int // 0 = serial (the default 1 MiB threshold is never reached); -1 = parallel at the current GOMAXPROCS (at least 2)
}

var csvImportModes = []csvImportMode{
	{"serial", 0},
	{"parallel-2", 2},
	{"parallel-3", 3},
	{"parallel-4", 4},
}

// withCSVImportMode runs fn with parseCSV forced into mode. It
// changes package and runtime globals, so no test that calls it may run
// in parallel.
func withCSVImportMode(mode csvImportMode, fn func()) {
	if mode.workers == 0 {
		fn()
		return
	}
	oldThreshold := csvParallelThreshold
	oldProcs := runtime.GOMAXPROCS(0)
	if mode.workers > 0 || oldProcs < 2 {
		// Changing GOMAXPROCS stops the world, so the fuzz mode keeps
		// the current value when it already allows parallel ranges.
		runtime.GOMAXPROCS(max(mode.workers, 2))
	}
	csvParallelThreshold = 1
	defer func() {
		csvParallelThreshold = oldThreshold
		runtime.GOMAXPROCS(oldProcs)
	}()
	fn()
}

// diffImport compares one parseCSV result with the oracle's and
// describes the first difference in the importer's words, or returns ""
// when they agree.
func diffImport(gotRows []Row, gotErrs []RowError, gotErr error, wantRows []Row, wantErrs []RowError, wantErr error) string {
	switch {
	case (gotErr == nil) != (wantErr == nil):
		return fmt.Sprintf("fatal error: fast path %v, stdlib %v", gotErr, wantErr)
	case gotErr != nil && gotErr.Error() != wantErr.Error():
		return fmt.Sprintf("fatal error: fast path %q, stdlib %q", gotErr, wantErr)
	}
	for i := 0; i < max(len(gotRows), len(wantRows)); i++ {
		if i >= len(gotRows) {
			return fmt.Sprintf("fast path drops imported row %s", describeRow(wantRows[i]))
		}
		if i >= len(wantRows) {
			return fmt.Sprintf("fast path imports extra row %s", describeRow(gotRows[i]))
		}
		if g, w := gotRows[i], wantRows[i]; !sameRow(g, w) {
			return fmt.Sprintf("imported row %d: fast path %s, stdlib %s", i, describeRow(g), describeRow(w))
		}
	}
	for i := 0; i < max(len(gotErrs), len(wantErrs)); i++ {
		if i >= len(gotErrs) {
			return fmt.Sprintf("fast path drops row error %+v", wantErrs[i])
		}
		if i >= len(wantErrs) {
			return fmt.Sprintf("fast path reports extra row error %+v", gotErrs[i])
		}
		if gotErrs[i] != wantErrs[i] {
			return fmt.Sprintf("row error %d: fast path %+v, stdlib %+v", i, gotErrs[i], wantErrs[i])
		}
	}
	return ""
}

func sameRow(g, w Row) bool {
	return g.Row == w.Row && g.SKU == w.SKU && g.Name == w.Name && g.TierLabel == w.TierLabel &&
		g.UnitsPerPack == w.UnitsPerPack && g.MinPacks == w.MinPacks &&
		equalStrPtr(g.Description, w.Description) && equalStrPtr(g.Category, w.Category) &&
		equalStrPtr(g.StockStatus, w.StockStatus) && equalBoolPtr(g.Active, w.Active) &&
		equalInt64Ptr(g.PriceCents, w.PriceCents) && equalInt64Ptr(g.PackPriceCents, w.PackPriceCents)
}

func describeRow(r Row) string {
	s := fmt.Sprintf("{row %d sku %q name %q tier %q units %d min %d", r.Row, r.SKU, r.Name, r.TierLabel, r.UnitsPerPack, r.MinPacks)
	if r.Description != nil {
		s += fmt.Sprintf(" description %q", *r.Description)
	}
	if r.Category != nil {
		s += fmt.Sprintf(" category %q", *r.Category)
	}
	if r.StockStatus != nil {
		s += fmt.Sprintf(" stock %q", *r.StockStatus)
	}
	if r.Active != nil {
		s += fmt.Sprintf(" active %v", *r.Active)
	}
	if r.PriceCents != nil {
		s += fmt.Sprintf(" price_cents %d", *r.PriceCents)
	}
	if r.PackPriceCents != nil {
		s += fmt.Sprintf(" pack_price_cents %d", *r.PackPriceCents)
	}
	return s + "}"
}

// checkCSVImport runs parseCSV on data in the current mode and
// compares it with the oracle.
func checkCSVImport(data []byte, wantRows []Row, wantErrs []RowError, wantErr error) string {
	// parseCSV keeps references into data; give it its own copy.
	own := append([]byte(nil), data...)
	gotRows, gotErrs, gotErr := parseCSV(own)
	return diffImport(gotRows, gotErrs, gotErr, wantRows, wantErrs, wantErr)
}

// csvEquivHeaders are the file starts the bounded check puts before
// every enumerated body. The empty start makes the body the whole file
// (header search, delimiter sniff, empty-file errors); the others give
// the body data rows with a comma or semicolon header, a price column,
// a BOM and CRLF line ends.
var csvEquivHeaders = []string{
	"",
	"sku,name\n",
	"sku;name;precio\n",
	"\ufeffsku;nombre;activo\r\n",
}

// csvEquivAlphabet is every byte class the fast path branches on: a
// plain cell byte, a digit, both delimiters, double quote, LF, CR, an
// ASCII space (trimmed; tab, VT and FF take the same branches), a
// non-ASCII space (U+00A0, trimmed only through the UTF-8 decode branch)
// and U+0085 (a space to unicode.IsSpace whose second byte is below 0xA0).
var csvEquivAlphabet = []string{"a", "1", ",", ";", "\"", "\n", "\r", " ", "\u00a0", "\u0085"}

func csvEquivMaxLen(t testing.TB) int {
	raw := os.Getenv("CSV_EQUIV_MAX_LEN")
	if raw == "" {
		return 4
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 || n > 8 {
		t.Fatalf("CSV_EQUIV_MAX_LEN=%q: want a whole number from 0 to 8", raw)
	}
	return n
}

// TestImportCSVMatchesStdlibBounded checks every body of up to
// CSV_EQUIV_MAX_LEN alphabet symbols behind every header, in every
// mode. It reports how many inputs differ and the shortest few.
func TestImportCSVMatchesStdlibBounded(t *testing.T) {
	maxLen := csvEquivMaxLen(t)
	const shown = 8
	total, failures := 0, 0
	var examples []string
	// Inputs go in batches so the oracle runs once per input and each
	// mode switch (a GOMAXPROCS change) happens once per batch.
	const batchSize = 1 << 14
	type want struct {
		rows []Row
		errs []RowError
		err  error
	}
	batch := make([][]byte, 0, batchSize)
	wants := make([]want, 0, batchSize)
	flush := func() {
		for _, in := range batch {
			rows, errs, err := referenceImportCSV(in)
			wants = append(wants, want{rows, errs, err})
		}
		for _, mode := range csvImportModes {
			withCSVImportMode(mode, func() {
				for i, in := range batch {
					diff := checkCSVImport(in, wants[i].rows, wants[i].errs, wants[i].err)
					if diff == "" {
						continue
					}
					failures++
					if len(examples) < shown {
						examples = append(examples, fmt.Sprintf("  [%s] input %q: %s", mode.name, in, diff))
					}
				}
			})
		}
		total += len(batch)
		batch, wants = batch[:0], wants[:0]
	}
	k := len(csvEquivAlphabet)
	for _, header := range csvEquivHeaders {
		// Shortest bodies first, so the first examples are the smallest.
		for length := 0; length <= maxLen; length++ {
			count := 1
			for range length {
				count *= k
			}
			for n := range count {
				var b strings.Builder
				b.WriteString(header)
				for digit, rest := 0, n; digit < length; digit, rest = digit+1, rest/k {
					b.WriteString(csvEquivAlphabet[rest%k])
				}
				batch = append(batch, []byte(b.String()))
				if len(batch) == batchSize {
					flush()
				}
			}
		}
	}
	flush()
	t.Logf("checked %d inputs (bodies up to %d symbols over %d headers) in %d modes", total, maxLen, len(csvEquivHeaders), len(csvImportModes))
	if failures > 0 {
		t.Fatalf("parseCSV disagrees with encoding/csv on %d input/mode pairs; first %d:\n%s",
			failures, len(examples), strings.Join(examples, "\n"))
	}
}

// FuzzImportCSVMatchesStdlib is the same property over arbitrary bytes.
// Each input runs serially and in parallel mode at the current
// GOMAXPROCS (at least 2 workers, at most 8).
func FuzzImportCSVMatchesStdlib(f *testing.F) {
	seeds := []string{
		"",
		"sku,name\nA-1,Taza\n",
		"sku;name;precio\nA-1;Taza;1.234,56\r\nB-2; Vaso ;2,50\n\n",
		"\ufeffSKU;Nombre;Categoría;Precio;Stock;Activo\nTAZA-1;Taza;Bazar;1.234,56;IN_STOCK;SÍ\n",
		"sku,name,precio\nA-1,Taza,\"1,234.56\"\n",
		"sku;name\n\u00a0A-1;\u0085Taza\r",
		"\n \nsku;name\n\r\n\r\r\nA;B\n",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		wantRows, wantErrs, wantErr := referenceImportCSV(data)
		for _, mode := range []csvImportMode{{"serial", 0}, {"parallel", -1}} {
			var diff string
			withCSVImportMode(mode, func() {
				diff = checkCSVImport(data, wantRows, wantErrs, wantErr)
			})
			if diff != "" {
				t.Fatalf("[%s] input %q: %s", mode.name, data, diff)
			}
		}
	})
}

func equalStrPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func equalBoolPtr(a, b *bool) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func equalInt64Ptr(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
