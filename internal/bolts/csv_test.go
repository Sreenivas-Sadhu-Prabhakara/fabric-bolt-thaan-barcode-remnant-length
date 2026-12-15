package bolts

import (
	"encoding/csv"
	"strings"
	"testing"
)

func TestStockCSVWritesUnknownAsWordsNotZero(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-01", "COTTON", "L-1", 12_500, BasisMeasured, at(-10))
	mustCut(t, r, "TH-01", 2_500, at(-1))
	receive(t, r, "TH-02", "COTTON", "L-1", 0, BasisNotRecorded, at(-10))
	p := r.Replay(Today(testNow))

	out, err := p.StockCSV(r.Settings, r.Shop)
	if err != nil {
		t.Fatal(err)
	}
	body := strings.SplitN(out, "\n#", 2)
	rows, err := csv.NewReader(strings.NewReader(body[0])).ReadAll()
	if err != nil {
		t.Fatalf("the stock CSV does not parse: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected a header and two bolts, got %d rows", len(rows))
	}
	header := rows[0]
	if !strings.Contains(strings.Join(header, ","), "remaining (m)") {
		t.Error("every length column must carry its unit in the header")
	}
	if !strings.Contains(strings.Join(header, ","), "value (INR)") {
		t.Error("the money column must carry its currency")
	}
	var unknownRow []string
	for _, row := range rows[1:] {
		if row[0] == "TH-02" {
			unknownRow = row
		}
	}
	if unknownRow == nil {
		t.Fatal("the unmeasured bolt must be in the export")
	}
	joined := strings.Join(unknownRow, ",")
	// The columns that cannot be known for this bolt must say so in words. A
	// spreadsheet will happily total a column of zeros that mean "unknown",
	// and nobody will ever know it did. (Its cut total IS nought — no cut has
	// been recorded — and that is a real figure, not an unknown one.)
	for _, column := range []string{"start length (m)", "remaining (m)", "value (INR)"} {
		at := -1
		for i, name := range header {
			if name == column {
				at = i
			}
		}
		if at < 0 {
			t.Fatalf("no %q column in %v", column, header)
		}
		if unknownRow[at] != notKnown {
			t.Errorf("column %q for an unmeasured bolt is %q, want %q — a zero here would be totalled as cloth that is not there", column, unknownRow[at], notKnown)
		}
	}
	if !strings.Contains(joined, notKnown) {
		t.Errorf("the row must say the figure is not known: %q", joined)
	}
	// The rounding rule and the caveat go at the foot so a total is never read
	// without them.
	if !strings.Contains(out, "half up") || !strings.Contains(out, "NOT in this total") {
		t.Error("the export must carry the rounding rule and the caveat")
	}
	// And the derivation travels with the row.
	for _, row := range rows[1:] {
		if row[0] == "TH-01" && !strings.Contains(row[len(row)-1], "12.500") {
			t.Errorf("the derivation column must let a disputed figure be traced: %q", row[len(row)-1])
		}
	}
}

func TestLedgerCSVKeepsSupersededEntriesAndBothKindsOfTime(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-01", "COTTON", "L-1", 30_000, BasisMeasured, at(-10))
	wrong := mustCut(t, r, "TH-01", 12_000, at(-5))
	if _, err := r.Append(Entry{Kind: KindCut, BoltCode: "TH-01", EventDate: Today(at(-5)),
		LengthMM: 1_200, Supersedes: wrong.Seq, Note: "decimal place"}, testNow); err != nil {
		t.Fatal(err)
	}
	p := r.Replay(Today(testNow))

	out, err := r.LedgerCSV(p)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if err != nil {
		t.Fatalf("the ledger CSV does not parse: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("every entry must be exported, superseded ones included: got %d rows", len(rows))
	}
	header := strings.Join(rows[0], ",")
	for _, want := range []string{"recorded at (machine clock)", "event date (asserted)", "superseded by", "live"} {
		if !strings.Contains(header, want) {
			t.Errorf("the export must label the two kinds of time and the supersede chain; %q missing", want)
		}
	}
	liveCol, supersededCol := len(rows[0])-5, len(rows[0])-6
	_ = supersededCol
	var dead int
	for _, row := range rows[1:] {
		if row[liveCol] == "no" {
			dead++
		}
	}
	if dead != 1 {
		t.Errorf("exactly one entry should be marked not live, got %d", dead)
	}
}
