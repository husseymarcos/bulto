package spreadsheet

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"path"
	"strconv"
	"strings"
)

// readXLSX streams the first worksheet of an Excel file.
func readXLSX(data []byte) ([]Row, []RowError, error) {
	rows, err := readFirstSheet(data)
	if err != nil {
		if _, ok := errors.AsType[*FileError](err); ok {
			return nil, nil, err
		}
		return nil, nil, &FileError{
			Message: "No pudimos abrir el Excel. Guardalo de nuevo como .xlsx y probá otra vez.", Err: err,
		}
	}
	return rows.finish()
}

func readFirstSheet(data []byte) (*table, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[strings.TrimPrefix(f.Name, "/")] = f
	}
	sheetPath, err := firstSheetPath(files)
	if err != nil {
		return nil, err
	}
	sheet, ok := files[sheetPath]
	if !ok {
		return nil, fmt.Errorf("missing worksheet %q", sheetPath)
	}
	var sharedStrings []string
	if shared, ok := files["xl/sharedStrings.xml"]; ok {
		if sharedStrings, err = readSharedStrings(shared); err != nil {
			return nil, err
		}
	}
	rc, err := sheet.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	// Rough row hint from uncompressed XML size (~300 bytes/row).
	rows := newTable(int(sheet.UncompressedSize64 / 300))
	if err := streamWorksheet(rc, sharedStrings, rows); err != nil {
		return nil, err
	}
	return rows, nil
}

type xlsxWorkbook struct {
	Sheets []struct {
		RID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		ID  string `xml:"id,attr"`
	} `xml:"sheets>sheet"`
}

type xlsxRels struct {
	Rels []struct {
		ID     string `xml:"Id,attr"`
		Target string `xml:"Target,attr"`
	} `xml:"Relationship"`
}

func firstSheetPath(files map[string]*zip.File) (string, error) {
	wbFile, ok := files["xl/workbook.xml"]
	if !ok {
		return "", errors.New("missing xl/workbook.xml")
	}
	rc, err := wbFile.Open()
	if err != nil {
		return "", err
	}
	var wb xlsxWorkbook
	err = xml.NewDecoder(rc).Decode(&wb)
	rc.Close()
	if err != nil {
		return "", err
	}
	if len(wb.Sheets) == 0 {
		return "", &FileError{Message: "El Excel no tiene hojas."}
	}
	rid := wb.Sheets[0].RID
	if rid == "" {
		rid = wb.Sheets[0].ID
	}

	relsFile, ok := files["xl/_rels/workbook.xml.rels"]
	if !ok {
		return "xl/worksheets/sheet1.xml", nil
	}
	rc, err = relsFile.Open()
	if err != nil {
		return "", err
	}
	var rels xlsxRels
	err = xml.NewDecoder(rc).Decode(&rels)
	rc.Close()
	if err != nil {
		return "", err
	}
	for _, r := range rels.Rels {
		if r.ID == rid {
			target := strings.ReplaceAll(r.Target, "\\", "/")
			if strings.HasPrefix(target, "/") {
				return strings.TrimPrefix(path.Clean(target), "/"), nil
			}
			return path.Clean("xl/" + target), nil
		}
	}
	return "xl/worksheets/sheet1.xml", nil
}

const (
	xmlBufSize      = 64 << 10
	maxXMLEntityLen = 64
)

// streamXML tokenizes an XML stream with a single reusable 64 KiB reader,
// streaming character data into textBuf while onTag returns true and skipping
// comments, processing instructions, and uncollected CDATA sections.
func streamXML(r io.Reader, textBuf *strings.Builder, onTag func(tag, name []byte, closing, selfClosing bool) (bool, error)) error {
	br := bufio.NewReaderSize(r, xmlBufSize)
	var (
		collect bool
		pending []byte
	)

	for {
		chunk, err := br.ReadSlice('<')
		more := err == bufio.ErrBufferFull
		if len(chunk) > 0 || (len(pending) > 0 && !more) {
			text := chunk
			if !more && len(text) > 0 && text[len(text)-1] == '<' {
				text = text[:len(text)-1]
			}
			if collect && (len(text) > 0 || len(pending) > 0) {
				pending = writeXMLTextChunk(textBuf, pending, text, more)
			}
		}
		if more {
			continue
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}

		tag, err := readTag(br)
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		if len(tag) == 0 {
			continue
		}
		if tag[0] == '?' {
			if err := skipUntil(br, tag[1:], "?>"); err != nil {
				return err
			}
			continue
		}
		if tag[0] == '!' {
			if bytes.HasPrefix(tag, []byte("!--")) {
				if err := skipUntil(br, tag[len("!--"):], "-->"); err != nil {
					return err
				}
			} else if bytes.HasPrefix(tag, []byte("![CDATA[")) {
				if collect {
					cdata, err := readCDATA(br, tag)
					if err != nil {
						return err
					}
					textBuf.Write(cdata)
				} else if err := skipUntil(br, tag[len("![CDATA["):], "]]>"); err != nil {
					return err
				}
			}
			continue
		}

		closing := tag[0] == '/'
		selfClosing := !closing && tag[len(tag)-1] == '/'
		name := localTagName(tag, closing, selfClosing)
		collect, err = onTag(tag, name, closing, selfClosing)
		if err != nil {
			return err
		}
	}
}

// readSharedStrings extracts all <si> entries from xl/sharedStrings.xml into a
// flat slice, concatenating <t> text inside each <si> while skipping <rPh>
// phonetic runs.
func readSharedStrings(f *zip.File) ([]string, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	var out []string
	var buf strings.Builder
	inSI := false
	inRPh := false
	inT := false

	err = streamXML(rc, &buf, func(tag, name []byte, closing, selfClosing bool) (bool, error) {
		switch {
		case !closing && string(name) == "sst":
			if cnt := parseAttrInt(tag, "uniqueCount"); cnt > 0 {
				out = make([]string, 0, min(cnt, 1<<20))
			} else if cnt := parseAttrInt(tag, "count"); cnt > 0 {
				out = make([]string, 0, min(cnt, 1<<20))
			}
		case !closing && string(name) == "si":
			if selfClosing {
				out = append(out, "")
			} else {
				inSI = true
				buf.Reset()
			}
		case closing && string(name) == "si":
			if inSI {
				out = append(out, buf.String())
				inSI = false
			}
		case !closing && string(name) == "rPh":
			if !selfClosing {
				inRPh = true
			}
		case closing && string(name) == "rPh":
			inRPh = false
		case !closing && string(name) == "t":
			if !selfClosing {
				inT = true
			}
		case closing && string(name) == "t":
			inT = false
		}
		return inT && !inRPh, nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// streamWorksheet streams <row> elements from a worksheet XML straight into
// rows with a single reusable row slice.
func streamWorksheet(r io.Reader, sharedStrings []string, rows *table) error {
	cells := make([]cell, 0, 16)
	var valBuf strings.Builder

	var (
		inRow     bool
		rowNum    int64
		prevRow   int64
		inCell    bool
		cellCol   int
		prevCol   int
		cellType  byte // 0=number, 's'=shared, 'b'=bool, 'i'=inlineStr, 't'=str/e
		inVal     bool
		inInline  bool
		inInlineT bool
	)

	return streamXML(r, &valBuf, func(tag, name []byte, closing, selfClosing bool) (bool, error) {
		switch {
		case !closing && string(name) == "row":
			if rAttr := parseAttrInt(tag, "r"); rAttr > 0 {
				rowNum = int64(rAttr)
			} else {
				rowNum = prevRow + 1
			}
			prevRow = rowNum
			if !selfClosing {
				inRow = true
				cells = cells[:0]
				prevCol = -1
			}
		case closing && string(name) == "row":
			if inRow {
				if err := rows.feed(rowNum, cells); err != nil {
					return false, err
				}
				inRow = false
			}
		case !closing && string(name) == "c" && inRow:
			if selfClosing {
				return inVal || inInlineT, nil
			}
			inCell = true
			if col, ok := parseCellCol(tag); ok {
				cellCol = col
			} else {
				cellCol = prevCol + 1
			}
			prevCol = cellCol
			cellType = parseCellType(tag)
			valBuf.Reset()
		case closing && string(name) == "c" && inCell:
			val := resolveCellValue(cellType, valBuf.String(), sharedStrings)
			if val.text != "" {
				if cellCol >= len(cells) {
					for len(cells) <= cellCol {
						cells = append(cells, cell{})
					}
				}
				cells[cellCol] = val
			}
			inCell = false
			inVal = false
			inInline = false
			inInlineT = false
		case !closing && string(name) == "v" && inCell:
			if !selfClosing {
				inVal = true
			}
		case closing && string(name) == "v" && inCell:
			inVal = false
		case !closing && string(name) == "is" && inCell:
			if !selfClosing {
				inInline = true
				cellType = 'i'
			}
		case closing && string(name) == "is" && inCell:
			inInline = false
			inInlineT = false
		case !closing && string(name) == "t" && inInline:
			if !selfClosing {
				inInlineT = true
			}
		case closing && string(name) == "t" && inInline:
			inInlineT = false
		}
		return inVal || inInlineT, nil
	})
}

func resolveCellValue(cellType byte, raw string, sharedStrings []string) cell {
	switch cellType {
	case 0:
		return numberCell(raw)
	case 's':
		idx, err := strconv.Atoi(raw)
		if err == nil && idx >= 0 && idx < len(sharedStrings) {
			return cell{text: sharedStrings[idx]}
		}
		return cell{}
	case 'b':
		if raw == "1" {
			return cell{text: "TRUE"}
		}
		if raw == "0" {
			return cell{text: "FALSE"}
		}
	}
	return cell{text: raw}
}

// numberCell reads a stored number the way Excel shows it. Excel writes the
// nearest binary double with 17 digits (19.99 is stored as
// 19.989999999999998) but only ever displays 15 significant ones.
func numberCell(raw string) cell {
	raw = strings.TrimSpace(raw)
	if len(raw) <= 15 && isDigits(raw) {
		return cell{text: raw, number: raw != ""}
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return cell{text: raw}
	}
	shown, err := strconv.ParseFloat(strconv.FormatFloat(value, 'e', 14, 64), 64)
	if err != nil {
		return cell{text: raw}
	}
	return cell{text: strconv.FormatFloat(shown, 'f', -1, 64), number: true}
}

func isDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func readTag(br *bufio.Reader) ([]byte, error) {
	slice, err := br.ReadSlice('>')
	if err == nil {
		return slice[:len(slice)-1], nil
	}
	if err != bufio.ErrBufferFull {
		return nil, err
	}
	var full []byte
	full = append(full, slice...)
	for {
		slice, err = br.ReadSlice('>')
		full = append(full, slice...)
		if err == nil {
			return full[:len(full)-1], nil
		}
		if err != bufio.ErrBufferFull {
			return nil, err
		}
	}
}

func skipUntil(br *bufio.Reader, body []byte, end string) error {
	need := len(end)
	if len(body) >= need-1 && string(body[len(body)-(need-1):]) == end[:need-1] {
		return nil
	}
	// Keep a rolling window of the last need bytes across ErrBufferFull chunks.
	var tail [8]byte
	tailLen := 0
	for {
		chunk, err := br.ReadSlice('>')
		if err != nil && err != bufio.ErrBufferFull {
			return err
		}
		if len(chunk) >= need {
			copy(tail[:need], chunk[len(chunk)-need:])
			tailLen = need
		} else if len(chunk) > 0 {
			if tailLen+len(chunk) > need {
				drop := tailLen + len(chunk) - need
				copy(tail[:], tail[drop:tailLen])
				tailLen -= drop
			}
			copy(tail[tailLen:], chunk)
			tailLen += len(chunk)
		}
		if err == nil && tailLen == need && string(tail[:need]) == end {
			return nil
		}
	}
}

func readCDATA(br *bufio.Reader, initial []byte) ([]byte, error) {
	body := initial[len("![CDATA["):]
	if bytes.HasSuffix(body, []byte("]]")) {
		return body[:len(body)-2], nil
	}
	var out []byte
	out = append(out, body...)
	out = append(out, '>')
	for {
		chunk, err := br.ReadSlice('>')
		out = append(out, chunk...)
		if err == nil && bytes.HasSuffix(out, []byte("]]>")) {
			return out[:len(out)-3], nil
		}
		if err != nil && err != bufio.ErrBufferFull {
			return nil, err
		}
	}
}

func localTagName(tag []byte, closing, selfClosing bool) []byte {
	start := 0
	if closing {
		start = 1
	}
	end := len(tag)
	if selfClosing && end > start {
		end--
	}
	for i := start; i < end; i++ {
		if tag[i] == ' ' || tag[i] == '\t' || tag[i] == '\r' || tag[i] == '\n' {
			end = i
			break
		}
	}
	name := tag[start:end]
	if colon := bytes.IndexByte(name, ':'); colon >= 0 {
		name = name[colon+1:]
	}
	return name
}

func findAttr(tag []byte, attr string) ([]byte, bool) {
	n := len(attr)
	for i := 1; i+n+2 < len(tag); i++ {
		c := tag[i-1]
		if c != ' ' && c != '\t' && c != '\r' && c != '\n' {
			continue
		}
		if string(tag[i:i+n]) != attr || tag[i+n] != '=' {
			continue
		}
		q := tag[i+n+1]
		if q != '"' && q != '\'' {
			continue
		}
		valStart := i + n + 2
		valEnd := bytes.IndexByte(tag[valStart:], q)
		if valEnd < 0 {
			return nil, false
		}
		return tag[valStart : valStart+valEnd], true
	}
	return nil, false
}

func parseAttrInt(tag []byte, attr string) int {
	val, ok := findAttr(tag, attr)
	if !ok || len(val) == 0 {
		return 0
	}
	n := 0
	for _, b := range val {
		if b < '0' || b > '9' {
			return 0
		}
		n = n*10 + int(b-'0')
	}
	return n
}

func parseCellCol(tag []byte) (int, bool) {
	val, ok := findAttr(tag, "r")
	if !ok || len(val) == 0 {
		return 0, false
	}
	col := 0
	letters := 0
	for _, b := range val {
		if b >= 'A' && b <= 'Z' {
			col = col*26 + int(b-'A'+1)
			letters++
		} else if b >= 'a' && b <= 'z' {
			col = col*26 + int(b-'a'+1)
			letters++
		} else {
			break
		}
	}
	if letters == 0 {
		return 0, false
	}
	return col - 1, true
}

func parseCellType(tag []byte) byte {
	val, ok := findAttr(tag, "t")
	if !ok || len(val) == 0 {
		return 0
	}
	switch string(val) {
	case "n":
		return 0
	case "s":
		return 's'
	case "b":
		return 'b'
	case "inlineStr":
		return 'i'
	default:
		return 't'
	}
}

// writeXMLTextChunk appends XML text to buf, carrying an incomplete trailing
// "&..." entity in pending across ErrBufferFull chunk boundaries (more == true).
func writeXMLTextChunk(buf *strings.Builder, pending, text []byte, more bool) []byte {
	if len(pending) > 0 {
		limit := min(len(text), maxXMLEntityLen-len(pending))
		stop := -1
		var stopByte byte
		for i := 0; i < limit; i++ {
			if text[i] == ';' || text[i] == '&' {
				stop = i
				stopByte = text[i]
				break
			}
		}
		switch {
		case stop >= 0 && stopByte == ';':
			pending = append(pending, text[:stop+1]...)
			writeXMLText(buf, pending)
			pending = pending[:0]
			text = text[stop+1:]
		case stop >= 0 && stopByte == '&':
			buf.Write(pending)
			buf.Write(text[:stop])
			pending = pending[:0]
			text = text[stop:]
		case more && len(pending)+len(text) < maxXMLEntityLen:
			return append(pending, text...)
		default:
			buf.Write(pending)
			pending = pending[:0]
		}
	}
	if more && len(text) > 0 {
		tailStart := max(0, len(text)-maxXMLEntityLen)
		if rel := bytes.LastIndexByte(text[tailStart:], '&'); rel >= 0 {
			amp := tailStart + rel
			if bytes.IndexByte(text[amp:], ';') < 0 {
				pending = append(pending[:0], text[amp:]...)
				text = text[:amp]
			}
		}
	}
	if len(text) > 0 {
		writeXMLText(buf, text)
	}
	return pending
}

func writeXMLText(buf *strings.Builder, text []byte) {
	if bytes.IndexByte(text, '&') < 0 {
		buf.Write(text)
		return
	}
	buf.WriteString(html.UnescapeString(string(text)))
}
