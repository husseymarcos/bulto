package spreadsheet

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"runtime"
	"sync"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

// csvParallelThreshold is the size of the data after the header line at or
// above which readCSV splits it across workers. A var so tests can lower it.
var csvParallelThreshold = 1 << 20

var csvNewline = []byte{'\n'}

// readCSV reads a file the way encoding/csv does, with a delimiter sniffed
// from the first line. Lines parse in one pass without materializing the
// cells of the whole file, and large files split across parallel line ranges
// merged in file order, so the result is the same for any worker count.
// Quoted fields that span lines and syntax errors go to encoding/csv itself.
func readCSV(data []byte) ([]Row, []RowError, error) {
	// Excel on Windows saves CSV as Windows-1252 unless asked for UTF-8.
	if !utf8.Valid(data) {
		data = decodeWindows1252(data)
	}
	return parseCSV(data)
}

// windows1252High maps bytes 0x80-0x9F to their Windows-1252 characters.
// The five undefined slots decode to the Unicode replacement character,
// matching golang.org/x/text/encoding/charmap.Windows1252. Bytes 0xA0-0xFF
// are the same code points in Windows-1252 and Latin-1.
var windows1252High = [32]rune{
	'\u20ac', '\ufffd', '\u201a', '\u0192', '\u201e', '\u2026', '\u2020', '\u2021',
	'\u02c6', '\u2030', '\u0160', '\u2039', '\u0152', '\ufffd', '\u017d', '\ufffd',
	'\ufffd', '\u2018', '\u2019', '\u201c', '\u201d', '\u2022', '\u2013', '\u2014',
	'\u02dc', '\u2122', '\u0161', '\u203a', '\u0153', '\ufffd', '\u017e', '\u0178',
}

func decodeWindows1252(data []byte) []byte {
	out := make([]byte, 0, len(data)+len(data)/8)
	for _, b := range data {
		var r rune
		switch {
		case b < 0x80:
			r = rune(b)
		case b < 0xa0:
			r = windows1252High[b-0x80]
		default:
			r = rune(b)
		}
		out = utf8.AppendRune(out, r)
	}
	return out
}

func parseCSV(data []byte) ([]Row, []RowError, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	file := csvFile{data: data, delim: ','}
	if first, _, _ := bytes.Cut(data, csvNewline); bytes.Count(first, []byte(";")) > bytes.Count(first, []byte(",")) {
		file.delim = ';'
	}
	if len(data) == 0 {
		return nil, nil, errEmpty
	}
	// Zero-copy view: fields are substrings of data, which is never mutated.
	file.text = unsafe.String(unsafe.SliceData(data), len(data))

	rows := newTable(bytes.Count(data, csvNewline) + 1)
	headerLines, start, err := file.scan(rows, 0, len(data), 0, true)
	if err != nil {
		if errors.Is(err, errNeedsStdlib) || bytes.IndexByte(data[start:], '"') >= 0 {
			return file.parseWithStdlib()
		}
		return nil, nil, err
	}
	if !rows.headed {
		return nil, nil, errEmpty
	}
	starts := csvRangeStarts(data, start)
	if len(starts) == 1 {
		if _, _, err := file.scan(rows, start, len(data), headerLines, false); err != nil {
			return file.parseWithStdlib()
		}
		return rows.finish()
	}
	return file.parseRanges(rows.columns, starts, headerLines)
}

// errNeedsStdlib stops the fast path at a line it cannot split.
var errNeedsStdlib = errors.New("spreadsheet: line needs encoding/csv")

type csvFile struct {
	data  []byte
	text  string
	delim byte
}

// scan feeds the lines in [pos, end) to rows, numbering them after the lines
// before. With headerOnly it stops once rows has its header. It returns how
// many lines it read and where it stopped.
func (f csvFile) scan(rows *table, pos, end int, before int64, headerOnly bool) (lines int64, next int, err error) {
	fields := make([]cell, 0, 16)
	var slab quoteSlab
	for pos < end {
		lineEnd, next := csvLineBounds(f.data, pos, end)
		lines++
		if lineEnd > pos {
			var ok bool
			fields, ok = splitCSVLineAny(f.data, f.text, f.delim, pos, lineEnd, fields[:0], &slab)
			if !ok {
				return lines, next, errNeedsStdlib
			}
			if err := rows.feed(before+lines, fields); err != nil {
				return lines, next, err
			}
		}
		pos = next
		if headerOnly && rows.headed {
			break
		}
	}
	return lines, pos, nil
}

func (f csvFile) parseRanges(columns columnIndex, starts []int, headerLines int64) ([]Row, []RowError, error) {
	type part struct {
		rows  *table
		lines int64
		err   error
	}
	parts := make([]part, len(starts))
	var wg sync.WaitGroup
	for i, start := range starts {
		end := len(f.data)
		if i+1 < len(starts) {
			end = starts[i+1]
		}
		wg.Go(func() {
			rows := newTable(bytes.Count(f.data[start:end], csvNewline) + 1)
			rows.setColumns(columns)
			lines, _, err := f.scan(rows, start, end, 0, false)
			parts[i] = part{rows, lines, err}
		})
	}
	wg.Wait()
	merged := table{columns: columns, headed: true}
	total := 0
	for _, p := range parts {
		if p.err != nil {
			return f.parseWithStdlib()
		}
		total += len(p.rows.rows)
	}
	merged.rows = make([]Row, 0, total)
	before := headerLines
	for _, p := range parts {
		for i := range p.rows.rows {
			p.rows.rows[i].Row += before
		}
		for i := range p.rows.errs {
			p.rows.errs[i].Row += before
		}
		merged.rows = append(merged.rows, p.rows.rows...)
		merged.errs = append(merged.errs, p.rows.errs...)
		before += p.lines
	}
	return merged.finish()
}

// parseWithStdlib streams the file through encoding/csv. A syntax error
// anywhere wins over a missing column. A record that spans lines is one row,
// as it is in Excel.
func (f csvFile) parseWithStdlib() ([]Row, []RowError, error) {
	reader := csv.NewReader(bytes.NewReader(f.data))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	reader.Comma = rune(f.delim)
	reader.ReuseRecord = true

	rows := newTable(bytes.Count(f.data, csvNewline) + 1)
	var (
		headerErr error
		number    int64
		offset    int64
		cells     []cell
	)
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, csvError(err)
		}
		if headerErr != nil {
			continue
		}
		next := reader.InputOffset()
		number += 1 + leadingBlankLines(f.data[offset:next])
		offset = next
		cells = cells[:0]
		for _, text := range record {
			cells = append(cells, cell{text: text})
		}
		headerErr = rows.feed(number, cells)
	}
	if headerErr != nil {
		return nil, nil, headerErr
	}
	return rows.finish()
}

func leadingBlankLines(data []byte) int64 {
	var lines int64
	for {
		rest, ok := bytes.CutPrefix(data, csvNewline)
		if !ok {
			rest, ok = bytes.CutPrefix(data, []byte("\r\n"))
		}
		if !ok {
			return lines
		}
		data = rest
		lines++
	}
}

func csvError(err error) error {
	message := "No pudimos leer el CSV. Guardalo de nuevo y probá otra vez."
	if syntax, ok := errors.AsType[*csv.ParseError](err); ok {
		message = fmt.Sprintf("El CSV tiene comillas mal cerradas en la línea %d.", syntax.Line)
	}
	return &FileError{Message: message, Err: err}
}

// quoteSlab backs unescaped quoted fields (those containing doubled quotes "")
// in fixed-capacity byte slabs so previously returned strings are never
// invalidated by slice growth.
type quoteSlab struct {
	buf []byte
}

func (s *quoteSlab) unescape(src []byte) string {
	// Upper bound on unescaped length is len(src).
	if cap(s.buf)-len(s.buf) < len(src) {
		size := max(64<<10, len(src))
		s.buf = make([]byte, 0, size)
	}
	start := len(s.buf)
	for i := 0; i < len(src); i++ {
		c := src[i]
		s.buf = append(s.buf, c)
		if c == '"' {
			i++ // skip the second quote of ""
		}
	}
	out := s.buf[start:len(s.buf)]
	return unsafe.String(unsafe.SliceData(out), len(out))
}

// splitCSVLineAny splits a line that may contain single-line quoted fields.
// Lines without any '"' go straight to splitCSVLine. Returns ok=false when
// the line has a multiline/unclosed quote, a bare quote in an unquoted field,
// or trailing characters after a closing quote.
func splitCSVLineAny(data []byte, text string, delim byte, start, lineEnd int, fields []cell, slab *quoteSlab) ([]cell, bool) {
	if bytes.IndexByte(data[start:lineEnd], '"') < 0 {
		return splitCSVLine(data, text, delim, start, lineEnd, fields), true
	}
	return splitCSVLineQuoted(data, text, delim, start, lineEnd, fields, slab)
}

// splitCSVLineQuoted splits one line containing at least one '"' according to
// encoding/csv rules (TrimLeadingSpace=true, LazyQuotes=false).
func splitCSVLineQuoted(data []byte, text string, delim byte, start, lineEnd int, fields []cell, slab *quoteSlab) ([]cell, bool) {
	for {
		fs := start
		if fs < lineEnd && (data[fs] <= ' ' || data[fs] >= 0x80) {
			fs = trimLeadingSpace(data, start, lineEnd)
		}
		if fs < lineEnd && data[fs] == '"' {
			contentStart := fs + 1
			hasEscaped := false
			i := contentStart
			for {
				q := bytes.IndexByte(data[i:lineEnd], '"')
				if q < 0 {
					// Unclosed quote (multiline field or ErrQuote).
					return fields, false
				}
				q += i
				if q+1 < lineEnd && data[q+1] == '"' {
					hasEscaped = true
					i = q + 2
					continue
				}
				// Closing quote at q: must be followed by delim or lineEnd.
				if q+1 < lineEnd && data[q+1] != delim {
					return fields, false
				}
				if hasEscaped {
					fields = append(fields, cell{text: slab.unescape(data[contentStart:q])})
				} else {
					fields = append(fields, cell{text: text[contentStart:q]})
				}
				if q+1 == lineEnd {
					return fields, true
				}
				start = q + 2
				break
			}
			continue
		}
		end := lineEnd
		if i := bytes.IndexByte(data[fs:lineEnd], delim); i >= 0 {
			end = fs + i
		}
		if bytes.IndexByte(data[fs:end], '"') >= 0 {
			return fields, false
		}
		fields = append(fields, cell{text: text[fs:end]})
		if end == lineEnd {
			return fields, true
		}
		start = end + 1
	}
}

// csvLineBounds returns the end (excluding '\n', and a preceding '\r') and
// the next line start for the line beginning at pos, bounded by end.
func csvLineBounds(data []byte, pos, end int) (lineEnd, next int) {
	lineEnd, next = end, end
	if nl := bytes.IndexByte(data[pos:end], '\n'); nl >= 0 {
		lineEnd = pos + nl
		next = lineEnd + 1
	}
	if lineEnd > pos && data[lineEnd-1] == '\r' {
		lineEnd--
	}
	return lineEnd, next
}

// splitCSVLine fills fields with the line's fields (leading spaces trimmed),
// reusing the caller's buffer.
func splitCSVLine(data []byte, text string, delim byte, start, lineEnd int, fields []cell) []cell {
	for {
		end := lineEnd
		if i := bytes.IndexByte(data[start:lineEnd], delim); i >= 0 {
			end = start + i
		}
		fs := start
		if fs >= end || data[fs] <= ' ' || data[fs] >= 0x80 {
			fs = trimLeadingSpace(data, start, end)
		}
		fields = append(fields, cell{text: text[fs:end]})
		if end == lineEnd {
			return fields
		}
		start = end + 1
	}
}

// csvRangeStarts returns line-aligned range starts partitioning
// data[start:] into at most GOMAXPROCS (capped at 8) roughly equal ranges,
// or a single start when the remainder is small.
func csvRangeStarts(data []byte, start int) []int {
	remaining := len(data) - start
	workers := runtime.GOMAXPROCS(0)
	if workers > 8 {
		workers = 8
	}
	if remaining < csvParallelThreshold || workers <= 1 {
		return []int{start}
	}
	target := remaining / workers
	starts := []int{start}
	for i := 1; i < workers; i++ {
		at := start + i*target
		if at >= len(data) {
			break
		}
		nl := bytes.IndexByte(data[at:], '\n')
		if nl < 0 {
			break
		}
		if b := at + nl + 1; b > starts[len(starts)-1] && b < len(data) {
			starts = append(starts, b)
		}
	}
	return starts
}

func trimLeadingSpace(data []byte, start, end int) int {
	i := start
	for i < end {
		switch b := data[i]; {
		case b == ' ' || b == '\t' || b == '\r' || b == '\v' || b == '\f':
			i++
		case b >= 0x80:
			r, size := utf8.DecodeRune(data[i:end])
			if size > 0 && unicode.IsSpace(r) {
				i += size
			} else {
				return i
			}
		default:
			return i
		}
	}
	return i
}
