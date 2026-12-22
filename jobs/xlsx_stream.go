package jobs

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"math"
	"path"
	"strconv"
	"strings"

	"app/internal/catalog"
)

// parseXLSXStream streams the first worksheet of an XLSX archive directly into
// catalog.ImportRowParser without materializing a DOM or [][]string table.
func parseXLSXStream(data []byte) ([]catalog.ImportRow, []catalog.RowError, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, fmt.Errorf("could not open the Excel file: %w", err)
	}
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[strings.TrimPrefix(f.Name, "/")] = f
	}

	sheetPath, err := firstSheetPath(files)
	if err != nil {
		return nil, nil, err
	}
	sheetFile, ok := files[sheetPath]
	if !ok {
		return nil, nil, fmt.Errorf("could not open the Excel file: missing worksheet %q", sheetPath)
	}

	var sharedStrings []string
	if ssFile, ok := files["xl/sharedStrings.xml"]; ok {
		sharedStrings, err = readSharedStrings(ssFile)
		if err != nil {
			return nil, nil, fmt.Errorf("could not open the Excel file: %w", err)
		}
	}

	rc, err := sheetFile.Open()
	if err != nil {
		return nil, nil, fmt.Errorf("could not open the Excel file: %w", err)
	}
	defer rc.Close()

	// Rough row hint from uncompressed XML size (~300 bytes/row).
	hint := int(sheetFile.UncompressedSize64 / 300)
	parser := catalog.NewImportRowParser(hint)
	if err := streamWorksheet(rc, sharedStrings, parser); err != nil {
		return nil, nil, err
	}
	return parser.Finish()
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
		return "", fmt.Errorf("could not open the Excel file: missing xl/workbook.xml")
	}
	rc, err := wbFile.Open()
	if err != nil {
		return "", fmt.Errorf("could not open the Excel file: %w", err)
	}
	var wb xlsxWorkbook
	err = xml.NewDecoder(rc).Decode(&wb)
	rc.Close()
	if err != nil {
		return "", fmt.Errorf("could not open the Excel file: %w", err)
	}
	if len(wb.Sheets) == 0 {
		return "", fmt.Errorf("the Excel file has no sheets")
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
		return "", fmt.Errorf("could not open the Excel file: %w", err)
	}
	var rels xlsxRels
	err = xml.NewDecoder(rc).Decode(&rels)
	rc.Close()
	if err != nil {
		return "", fmt.Errorf("could not open the Excel file: %w", err)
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

// readSharedStrings extracts all <si> entries from xl/sharedStrings.xml into a
// flat slice, concatenating <t> text inside each <si> while skipping <rPh>
// phonetic runs.
func readSharedStrings(f *zip.File) ([]string, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	br := bufio.NewReaderSize(rc, 64<<10)
	var out []string
	var buf strings.Builder
	inSI := false
	inRPh := false
	inT := false

	for {
		chunk, err := br.ReadSlice('<')
		if len(chunk) > 0 {
			text := chunk
			if text[len(text)-1] == '<' {
				text = text[:len(text)-1]
			}
			if inT && !inRPh && len(text) > 0 {
				writeXMLText(&buf, text)
			}
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}

		// Read the tag up to '>'.
		tag, err := readTag(br)
		if err != nil {
			if err == io.EOF {
				return out, nil
			}
			return nil, err
		}
		if len(tag) == 0 || tag[0] == '?' {
			continue
		}
		if tag[0] == '!' {
			if bytes.HasPrefix(tag, []byte("!--")) {
				if err := skipUntil(br, tag, "-->"); err != nil {
					return nil, err
				}
			} else if bytes.HasPrefix(tag, []byte("![CDATA[")) {
				if inT && !inRPh {
					cdata, err := readCDATA(br, tag)
					if err != nil {
						return nil, err
					}
					buf.Write(cdata)
				} else if err := skipUntil(br, tag, "]]>"); err != nil {
					return nil, err
				}
			}
			continue
		}

		closing := tag[0] == '/'
		selfClosing := !closing && tag[len(tag)-1] == '/'
		name := localTagName(tag, closing, selfClosing)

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
	}
}

// streamWorksheet streams <row> elements from a worksheet XML straight into
// parser with a single reusable row slice.
func streamWorksheet(r io.Reader, sharedStrings []string, parser *catalog.ImportRowParser) error {
	br := bufio.NewReaderSize(r, 64<<10)
	cells := make([]catalog.Cell, 0, 16)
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

	for {
		chunk, err := br.ReadSlice('<')
		if len(chunk) > 0 {
			text := chunk
			if text[len(text)-1] == '<' {
				text = text[:len(text)-1]
			}
			if (inVal || inInlineT) && len(text) > 0 {
				writeXMLText(&valBuf, text)
			}
		}
		if err == bufio.ErrBufferFull {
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
		if len(tag) == 0 || tag[0] == '?' {
			continue
		}
		if tag[0] == '!' {
			if bytes.HasPrefix(tag, []byte("!--")) {
				if err := skipUntil(br, tag, "-->"); err != nil {
					return err
				}
			} else if bytes.HasPrefix(tag, []byte("![CDATA[")) {
				if inVal || inInlineT {
					cdata, err := readCDATA(br, tag)
					if err != nil {
						return err
					}
					valBuf.Write(cdata)
				} else if err := skipUntil(br, tag, "]]>"); err != nil {
					return err
				}
			}
			continue
		}

		closing := tag[0] == '/'
		selfClosing := !closing && tag[len(tag)-1] == '/'
		name := localTagName(tag, closing, selfClosing)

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
				if err := parser.Feed(rowNum, cells); err != nil {
					return err
				}
				inRow = false
			}
		case !closing && string(name) == "c" && inRow:
			if selfClosing {
				continue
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
			if val.Text != "" {
				if cellCol >= len(cells) {
					for len(cells) <= cellCol {
						cells = append(cells, catalog.Cell{})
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
	}
}

func resolveCellValue(cellType byte, raw string, sharedStrings []string) catalog.Cell {
	switch cellType {
	case 0:
		return numberCell(raw)
	case 's':
		idx, err := strconv.Atoi(raw)
		if err == nil && idx >= 0 && idx < len(sharedStrings) {
			return catalog.Cell{Text: sharedStrings[idx]}
		}
		return catalog.Cell{}
	case 'b':
		if raw == "1" {
			return catalog.Cell{Text: "TRUE"}
		}
		if raw == "0" {
			return catalog.Cell{Text: "FALSE"}
		}
	}
	return catalog.Cell{Text: raw}
}

// numberCell reads a stored number the way Excel shows it. Excel writes the
// nearest binary double with 17 digits (19.99 is stored as
// 19.989999999999998) but only ever displays 15 significant ones.
func numberCell(raw string) catalog.Cell {
	raw = strings.TrimSpace(raw)
	if len(raw) <= 15 && isDigits(raw) {
		return catalog.Cell{Text: raw, Number: raw != ""}
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return catalog.Cell{Text: raw}
	}
	shown, err := strconv.ParseFloat(strconv.FormatFloat(value, 'e', 14, 64), 64)
	if err != nil {
		return catalog.Cell{Text: raw}
	}
	return catalog.Cell{Text: strconv.FormatFloat(shown, 'f', -1, 64), Number: true}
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

func skipUntil(br *bufio.Reader, initial []byte, end string) error {
	if bytes.HasSuffix(initial, []byte(end[:len(end)-1])) {
		return nil
	}
	// Keep reading '>' chunks until the end marker matches.
	for {
		chunk, err := br.ReadSlice('>')
		if err != nil && err != bufio.ErrBufferFull {
			return err
		}
		if err == nil && len(chunk) >= len(end) && string(chunk[len(chunk)-len(end):]) == end {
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

func writeXMLText(buf *strings.Builder, text []byte) {
	if bytes.IndexByte(text, '&') < 0 {
		buf.Write(text)
		return
	}
	buf.WriteString(html.UnescapeString(string(text)))
}
