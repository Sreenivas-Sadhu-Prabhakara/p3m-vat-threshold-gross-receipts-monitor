package vatwatch

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
)

// csvHeader is the layout the tool writes and the one it expects when a file
// has no header row.
var csvHeader = []string{"date", "amount", "class", "reference", "note", "source"}

// columnNames maps the headings people actually use onto the six fields.
var columnNames = map[string]string{
	"date": "date", "invoice date": "date", "sale date": "date",
	"amount": "amount", "gross": "amount", "gross sales": "amount", "gross receipts": "amount", "total": "amount", "sales": "amount",
	"class": "class", "type": "class", "vat class": "class",
	"reference": "reference", "ref": "reference", "invoice": "reference", "invoice no": "reference", "invoice number": "reference", "or no": "reference", "si no": "reference",
	"note": "note", "notes": "note", "customer": "note", "description": "note", "particulars": "note",
	"source": "source", "branch": "source", "line": "source", "outlet": "source",
}

// WriteCSV writes the ledger as a spreadsheet, oldest entry first.
func WriteCSV(w io.Writer, l *Ledger) error {
	out := csv.NewWriter(w)
	if err := out.Write(csvHeader); err != nil {
		return err
	}
	for _, entry := range l.Entries {
		row := []string{
			string(entry.Date), PlainPesos(entry.Amount), string(entry.Class),
			guardCell(entry.Ref), guardCell(entry.Note), guardCell(entry.Source),
		}
		if err := out.Write(row); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// guardCell stops a spreadsheet from running a typed note as a formula when
// the export is opened: a cell that starts with =, +, - or @ gets a leading
// apostrophe, which spreadsheets show as plain text.
func guardCell(text string) string {
	if text != "" && strings.ContainsRune("=+-@", rune(text[0])) {
		return "'" + text
	}
	return text
}

// ReadCSV reads entries from a spreadsheet export. A row that cannot be read
// becomes a warning naming its line and is skipped; the rest of the file still
// comes in. Only a file with no usable layout at all is an error.
//
// With a header row, columns are matched by name in any order and unknown
// columns are ignored; date and amount are required. Without one, the columns
// are taken as date, amount, class, reference, note, source.
func ReadCSV(r io.Reader) (entries []Entry, warnings []string, err error) {
	in := csv.NewReader(r)
	in.FieldsPerRecord = -1
	in.TrimLeadingSpace = true
	in.LazyQuotes = true

	columns := map[string]int{}
	for i, name := range csvHeader {
		columns[name] = i
	}
	first := true
	for {
		record, readErr := in.Read()
		if errors.Is(readErr, io.EOF) {
			break
		}
		line, _ := in.FieldPos(0)
		if readErr != nil {
			var parseErr *csv.ParseError
			if errors.As(readErr, &parseErr) {
				warnings = append(warnings, fmt.Sprintf("line %d: could not be read as CSV and was skipped", parseErr.Line))
				first = false
				continue
			}
			return nil, nil, fmt.Errorf("could not read the file: %w", readErr)
		}
		if blank(record) {
			continue
		}
		if first {
			first = false
			record[0] = strings.TrimPrefix(record[0], "\xef\xbb\xbf") // Excel's byte-order mark
			if header, ok := readHeader(record); ok {
				if _, has := header["date"]; !has {
					return nil, nil, errors.New("the header row has no date column")
				}
				if _, has := header["amount"]; !has {
					return nil, nil, errors.New("the header row has no amount column")
				}
				columns = header
				continue
			}
		}
		cell := func(name string) string {
			index, ok := columns[name]
			if !ok || index >= len(record) {
				return ""
			}
			return strings.TrimSpace(record[index])
		}
		amount, amountErr := ParsePesos(cell("amount"))
		if amountErr != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", line, amountErr))
			continue
		}
		entry := Entry{
			Date:   Date(cell("date")),
			Amount: amount,
			Class:  Class(cell("class")),
			Ref:    strings.TrimPrefix(cell("reference"), "'"),
			Note:   strings.TrimPrefix(cell("note"), "'"),
			Source: strings.TrimPrefix(cell("source"), "'"),
		}
		if cleanErr := entry.clean(); cleanErr != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", line, cleanErr))
			continue
		}
		entries = append(entries, entry)
	}
	return entries, warnings, nil
}

// readHeader decides whether a first row is a header — it is if its first
// cell is not a date and at least one cell is a known heading — and maps it.
func readHeader(record []string) (map[string]int, bool) {
	if _, err := ParseDate(record[0]); err == nil {
		return nil, false
	}
	header := map[string]int{}
	for i, cell := range record {
		name := strings.ToLower(strings.TrimSpace(cell))
		name = strings.NewReplacer("_", " ", ".", "", "#", "no").Replace(name)
		if field, ok := columnNames[name]; ok {
			if _, taken := header[field]; !taken {
				header[field] = i
			}
		}
	}
	return header, len(header) > 0
}

func blank(record []string) bool {
	for _, cell := range record {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}
