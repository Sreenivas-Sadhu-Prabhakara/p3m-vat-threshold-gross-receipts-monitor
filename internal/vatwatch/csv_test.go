package vatwatch

import (
	"bytes"
	"strings"
	"testing"
)

func TestCSVRoundTrip(t *testing.T) {
	l := New()
	l.Add(Entry{Date: "2026-01-05", Amount: 123450, Ref: "SI-001", Note: "Reyes, Maria", Source: "Cubao"})
	l.Add(Entry{Date: "2026-01-06", Amount: -5000, Ref: "CM-001", Note: `returned "blue" item`})
	l.Add(Entry{Date: "2026-01-07", Amount: 99900, Class: Exempt, Note: "=SUM(A1:A9)"})

	var out bytes.Buffer
	if err := WriteCSV(&out, l); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.HasPrefix(text, "date,amount,class,reference,note,source\n") {
		t.Errorf("header: %q", text)
	}
	if !strings.Contains(text, `2026-01-05,1234.50,counted,SI-001,"Reyes, Maria",Cubao`) {
		t.Errorf("first row: %q", text)
	}
	if !strings.Contains(text, "'=SUM(A1:A9)") {
		t.Errorf("a note that looks like a formula must be written as text: %q", text)
	}

	back, warnings, err := ReadCSV(strings.NewReader(text))
	if err != nil || len(warnings) != 0 || len(back) != 3 {
		t.Fatalf("read back %d entries, warnings %v, err %v", len(back), warnings, err)
	}
	for i, entry := range back {
		want := l.Entries[i]
		want.ID = 0
		if entry != want {
			t.Errorf("row %d came back as %+v; want %+v", i, entry, want)
		}
	}
}

func TestReadCSVMatchesColumnsByNameInAnyOrder(t *testing.T) {
	file := "\xef\xbb\xbfInvoice No,Customer,Gross Sales,Invoice Date,Branch,Remarks\r\n" +
		"SI-10,Dela Cruz,\"₱12,500.00\",3/15/2026,Main,ignored\r\n" +
		"SI-11,Santos,800,2026-03-16,,\r\n"
	entries, warnings, err := ReadCSV(strings.NewReader(file))
	if err != nil || len(warnings) != 0 {
		t.Fatalf("warnings %v, err %v", warnings, err)
	}
	want := []Entry{
		{Date: "2026-03-15", Amount: 1250000, Class: Counted, Ref: "SI-10", Note: "Dela Cruz", Source: "Main"},
		{Date: "2026-03-16", Amount: 80000, Class: Counted, Ref: "SI-11", Note: "Santos"},
	}
	if len(entries) != 2 || entries[0] != want[0] || entries[1] != want[1] {
		t.Errorf("got %+v", entries)
	}
}

func TestReadCSVWithoutAHeaderUsesTheStandardOrder(t *testing.T) {
	entries, warnings, err := ReadCSV(strings.NewReader("2026-03-15,1000,exempt,SI-1,note,src\n2026-03-16,2000\n"))
	if err != nil || len(warnings) != 0 || len(entries) != 2 {
		t.Fatalf("entries %+v, warnings %v, err %v", entries, warnings, err)
	}
	if entries[0].Class != Exempt || entries[0].Source != "src" || entries[1].Amount != 200000 || entries[1].Class != Counted {
		t.Errorf("got %+v", entries)
	}
}

func TestReadCSVSkipsBadRowsAndNamesTheirLines(t *testing.T) {
	file := "date,amount,class\n" +
		"2026-03-15,1000,\n" + // line 2, good
		"2026-02-30,1000,\n" + // line 3, not a day
		"2026-03-16,abc,\n" + // line 4, not an amount
		"\n" + // blank
		"2026-03-17,0,\n" + // line 6, nought
		"2026-03-18,50,zero-rated\n" + // line 7, unknown class
		"2026-03-19,75.5,exempt\n" // line 8, good
	entries, warnings, err := ReadCSV(strings.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[1].Amount != 7550 {
		t.Errorf("entries %+v", entries)
	}
	if len(warnings) != 4 {
		t.Fatalf("warnings %v", warnings)
	}
	for i, line := range []string{"line 3:", "line 4:", "line 6:", "line 7:"} {
		if !strings.HasPrefix(warnings[i], line) {
			t.Errorf("warning %d is %q; want it to start %q", i, warnings[i], line)
		}
	}
}

func TestReadCSVRefusesAHeaderWithoutDateOrAmount(t *testing.T) {
	if _, _, err := ReadCSV(strings.NewReader("customer,amount\nReyes,100\n")); err == nil {
		t.Error("a header with no date column should be an error")
	}
	if _, _, err := ReadCSV(strings.NewReader("date,customer\n2026-01-01,Reyes\n")); err == nil {
		t.Error("a header with no amount column should be an error")
	}
	entries, warnings, err := ReadCSV(strings.NewReader(""))
	if err != nil || len(entries) != 0 || len(warnings) != 0 {
		t.Errorf("an empty file is simply empty: %v %v %v", entries, warnings, err)
	}
}
