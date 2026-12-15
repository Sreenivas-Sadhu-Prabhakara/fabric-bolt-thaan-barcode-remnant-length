package bolts

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStockValueUsesTheStatedRoundingRuleAndShowsItsWorking(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-01", "COTTON", "L-1", 12_500, BasisMeasured, at(-10))
	mustCut(t, r, "TH-01", 2_500, at(-1))
	p := r.Replay(Today(testNow))

	rows, val := p.StockSheet(r.Settings, "INR")
	if len(rows) != 1 {
		t.Fatalf("expected one row, got %d", len(rows))
	}
	// 10.000 m at ₹180.00/m = ₹1800.00 = 180000 paise.
	if rows[0].ValueMinor != 180_000 || !rows[0].ValueKnown {
		t.Fatalf("value = %s (known=%v), want 1800.00", FormatMinor(rows[0].ValueMinor), rows[0].ValueKnown)
	}
	if val.TotalMinor != 180_000 {
		t.Errorf("total = %s, want 1800.00", FormatMinor(val.TotalMinor))
	}
	if !strings.Contains(val.RoundingRule, "half up") {
		t.Error("the rounding rule has to be on the face of the report")
	}
	// Trap 10: every value says what it came from.
	for _, want := range []string{"10.000", "180.00", "1800.00", "12.500"} {
		if !strings.Contains(rows[0].ValueSentence, want) {
			t.Errorf("the value sentence must show its working; %q missing from %q", want, rows[0].ValueSentence)
		}
	}
}

func TestAValuationNeverTreatsAnUnmeasuredBoltAsWorthNothing(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-01", "COTTON", "L-1", 10_000, BasisMeasured, at(-10))
	receive(t, r, "TH-02", "COTTON", "L-1", 0, BasisNotRecorded, at(-10))
	receive(t, r, "TH-03", "COTTON", "L-1", 20_000, BasisSupplierLabel, at(-10))
	p := r.Replay(Today(testNow))

	rows, val := p.StockSheet(r.Settings, "INR")
	if val.UnknownBolts != 1 || val.UnknownCodes[0] != "TH-02" {
		t.Fatalf("the unmeasured bolt must be counted out separately and named: %+v", val)
	}
	if val.MeasuredBolts != 1 || val.SupplierFigureBolts != 1 {
		t.Errorf("measured and supplier-figure bolts must be kept apart: measured=%d supplier=%d", val.MeasuredBolts, val.SupplierFigureBolts)
	}
	for _, want := range []string{"NOT in this total", "understates", "TH-02"} {
		if !strings.Contains(val.Caveat, want) {
			t.Errorf("the caveat must say the total understates the stock and name the bolt; %q missing from %q", want, val.Caveat)
		}
	}
	for _, row := range rows {
		if row.Code == "TH-02" {
			if row.ValueKnown || row.ValueMinor != 0 {
				t.Error("an unmeasured bolt has no value, and must not be valued")
			}
			if !strings.Contains(row.ValueSentence, "not a value of nought") {
				t.Errorf("the row must distinguish unknown from nought, got %q", row.ValueSentence)
			}
		}
	}
	// The unmeasured bolt is first: the stock sheet puts the rows that need a
	// human at the top.
	if rows[0].Code != "TH-02" {
		t.Errorf("the stock sheet should lead with the bolt nobody has measured, got %s", rows[0].Code)
	}
}

func TestABoltWithNoRateIsInTheMetreTotalAndNotTheMoneyTotal(t *testing.T) {
	r := newTestRegister(t)
	e := Entry{Kind: KindReceive, BoltCode: "TH-01", Basis: BasisMeasured, LengthMM: 10_000,
		Bolt: &BoltDetails{Design: "COTTON", ShadeLot: "L-1", WidthMM: 1118, RatePerMetreMinor: 0}}
	if _, err := r.Append(e, testNow); err != nil {
		t.Fatal(err)
	}
	_, val := r.Replay(Today(testNow)).StockSheet(r.Settings, "INR")
	if val.TotalMinor != 0 || val.TotalMM != 10_000 {
		t.Errorf("cloth with no rate is still cloth: total = %s over %s m", FormatMinor(val.TotalMinor), FormatMetres(val.TotalMM))
	}
	if val.NoRateBolts != 1 || !strings.Contains(val.Caveat, "no rate per metre") {
		t.Errorf("the caveat must explain the gap: %q", val.Caveat)
	}
}

func TestRemnantsListShortPiecesAndNeverHideTheUnmeasuredOnes(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-01", "COTTON", "L-1", 30_000, BasisMeasured, at(-20))
	mustCut(t, r, "TH-01", 29_200, at(-1)) // leaves 0.800 m
	receive(t, r, "TH-02", "SILK", "S-1", 20_000, BasisMeasured, at(-20))
	receive(t, r, "TH-03", "VOILE", "V-1", 0, BasisNotRecorded, at(-20))
	receive(t, r, "TH-04", "LAWN", "W-1", 400, BasisMeasured, at(-20))
	p := r.Replay(Today(testNow))

	rep := p.Remnants(r.Settings, "INR")
	if len(rep.Pieces) != 2 {
		t.Fatalf("expected two remnants, got %d", len(rep.Pieces))
	}
	if rep.Pieces[0].Code != "TH-04" {
		t.Errorf("shortest first: got %s", rep.Pieces[0].Code)
	}
	if rep.TotalMM != 1_200 {
		t.Errorf("remnant total = %s m, want 1.200 m", FormatMetres(rep.TotalMM))
	}
	if len(rep.UnknownCodes) != 1 || rep.UnknownCodes[0] != "TH-03" {
		t.Fatalf("the unmeasured bolt must be reported beside the list, not inside it: %+v", rep.UnknownCodes)
	}
	if !strings.Contains(rep.Note, "could not be assessed") {
		t.Errorf("a remnant list that silently omits unmeasured bolts reads as though there are none; note = %q", rep.Note)
	}
}

func TestMovementUsesAssertedEventDatesAndRefusesToInventARate(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-01", "COTTON", "L-1", 60_000, BasisMeasured, at(-60))
	mustCut(t, r, "TH-01", 10_000, at(-20)) // inside a 30-day window
	mustCut(t, r, "TH-01", 5_000, at(-10))  // inside
	mustCut(t, r, "TH-01", 20_000, at(-45)) // outside
	receive(t, r, "TH-02", "SILK", "S-1", 20_000, BasisMeasured, at(-60))
	p := r.Replay(Today(testNow))

	rows := p.Movement(r.Settings, 30)
	byDesign := map[string]MovementRow{}
	for _, row := range rows {
		byDesign[row.Design] = row
	}
	cotton := byDesign["COTTON"]
	if cotton.CutMM != 15_000 || cotton.CutCount != 2 {
		t.Fatalf("only the cuts inside the window count: %s m over %d cuts", FormatMetres(cotton.CutMM), cotton.CutCount)
	}
	if cotton.StockMM != 25_000 {
		t.Fatalf("stock = %s m, want 25.000 m", FormatMetres(cotton.StockMM))
	}
	// 25 m left, 15 m cut in 30 days → 25000 × 30 / 15000 = 50 days.
	if !cotton.CoverKnown || cotton.CoverDays != 50 {
		t.Errorf("cover = %d days (known=%v), want 50", cotton.CoverDays, cotton.CoverKnown)
	}

	silk := byDesign["SILK"]
	if silk.CoverKnown {
		t.Error("a design with no cuts in the window has no rate, so no cover can be computed from it")
	}
	if !strings.Contains(silk.Note, "not a rate of nought") {
		t.Errorf("no movement must not read as a rate; note = %q", silk.Note)
	}
}

func TestDriftReportIsTheSignalAndSaysWhenItHasNothingToSay(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-01", "COTTON", "L-1", 30_000, BasisMeasured, at(-60))
	p := r.Replay(Today(testNow))
	empty := p.Drift()
	if empty.Known {
		t.Error("with no second measurement there is no drift figure")
	}
	if !strings.Contains(empty.Note, "measured twice") {
		t.Errorf("the empty report must explain what would produce a figure, got %q", empty.Note)
	}

	mustCut(t, r, "TH-01", 20_000, at(-30))
	if _, err := r.Append(Entry{Kind: KindRemeasure, BoltCode: "TH-01", EventDate: Today(at(-2)),
		LengthMM: 9_500, Reason: "stock-take", By: "Raju"}, testNow); err != nil {
		t.Fatal(err)
	}
	p = r.Replay(Today(testNow))
	rep := p.Drift()
	if !rep.Known {
		t.Fatal("one bolt measured twice gives a drift figure")
	}
	if rep.TotalDriftMM != 500 {
		t.Errorf("total drift = %s m, want 0.500 m", FormatMetres(rep.TotalDriftMM))
	}
	// 500 mm over 20 m cut = 2500 mm per 100 m.
	if rep.Per100MCut != 2_500 {
		t.Errorf("drift per 100 m cut = %d mm, want 2500", rep.Per100MCut)
	}
	if !strings.Contains(rep.Note, "short of") {
		t.Errorf("the note must say which way the drift went, got %q", rep.Note)
	}
	if len(rep.Rows) != 1 || rep.Rows[0].Events[0].Reason != "stock-take" {
		t.Error("each measurement must carry its reason into the report")
	}
}

func TestDriftTheOtherWayIsReportedAsSuch(t *testing.T) {
	// Mills are routinely generous: a bolt can measure MORE than the book
	// said. That is information too, and reporting it as a loss would be
	// wrong.
	r := newTestRegister(t)
	receive(t, r, "TH-01", "COTTON", "L-1", 30_000, BasisSupplierLabel, at(-60))
	mustCut(t, r, "TH-01", 10_000, at(-30))
	if _, err := r.Append(Entry{Kind: KindRemeasure, BoltCode: "TH-01", EventDate: Today(at(-2)),
		LengthMM: 21_000, Reason: "measured on arrival at the new godown"}, testNow); err != nil {
		t.Fatal(err)
	}
	rep := r.Replay(Today(testNow)).Drift()
	if rep.TotalDriftMM != -1_000 {
		t.Fatalf("drift = %s m, want -1.000 m (the roll had MORE than the book said)", FormatMetres(rep.TotalDriftMM))
	}
	if !strings.Contains(rep.Note, "over") {
		t.Errorf("the note must say the roll came out over, got %q", rep.Note)
	}
}

func TestMeasureListPutsTheUnreconciledAndUnmeasuredFirst(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-FRESH", "COTTON", "L-1", 30_000, BasisMeasured, at(-2))
	receive(t, r, "TH-NOLEN", "COTTON", "L-1", 0, BasisNotRecorded, at(-2))
	receive(t, r, "TH-TICKET", "COTTON", "L-1", 30_000, BasisSupplierLabel, at(-2))
	receive(t, r, "TH-STALE", "COTTON", "L-1", 30_000, BasisMeasured, at(-200))
	receive(t, r, "TH-CUT", "COTTON", "L-1", 80_000, BasisMeasured, at(-10))
	mustCut(t, r, "TH-CUT", 60_000, at(-1))
	receive(t, r, "TH-FAULT", "COTTON", "L-1", 5_000, BasisMeasured, at(-10))
	r.Entries = append(r.Entries, Entry{Seq: 90, Kind: KindCut, BoltCode: "TH-FAULT", RecordedAt: testNow, EventDate: Today(at(-1)), LengthMM: 9_000})

	tasks := r.Replay(Today(testNow)).MeasureList(r.Settings)
	order := make([]string, 0, len(tasks))
	for _, task := range tasks {
		order = append(order, task.Code)
	}
	if len(tasks) != 5 {
		t.Fatalf("expected five bolts on the worklist, got %d: %v", len(tasks), order)
	}
	if order[0] != "TH-FAULT" {
		t.Errorf("the unreconciled bolt comes first, got %v", order)
	}
	if !strings.Contains(tasks[0].Why, "does not reconcile") {
		t.Errorf("each task must say why, got %q", tasks[0].Why)
	}
	for _, code := range []string{"TH-NOLEN", "TH-TICKET", "TH-STALE", "TH-CUT"} {
		found := false
		for _, got := range order {
			if got == code {
				found = true
			}
		}
		if !found {
			t.Errorf("%s should be on the worklist: %v", code, order)
		}
	}
	for _, got := range order {
		if got == "TH-FRESH" {
			t.Error("a bolt measured two days ago with nothing cut from it does not need measuring")
		}
	}
}

func TestNoReportEverSerialisesAListAsNull(t *testing.T) {
	// Found in a browser, not in a test: an empty remnant list encoded as
	// JSON null, and the page that read it threw rather than drawing an empty
	// list. A null where a list was promised either crashes the client or is
	// read as "nothing to report", and those are the two worst outcomes for a
	// report whose whole job is to say what it does not know.
	r := newTestRegister(t)
	receive(t, r, "TH-01", "COTTON", "L-1", 30_000, BasisMeasured, at(-10))
	p := r.Replay(Today(testNow))

	_, valuation := p.StockSheet(r.Settings, "INR")
	for name, body := range map[string]any{
		"availability":                 p.Available(r.Settings, "COTTON", "", 5_000),
		"availability (nothing found)": p.Available(r.Settings, "NOT A DESIGN", "", 5_000),
		"remnants":                     p.Remnants(r.Settings, "INR"),
		"drift":                        p.Drift(),
		"valuation":                    valuation,
	} {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if strings.Contains(string(raw), ":null") {
			t.Errorf("%s encodes a list or a value as null: %s", name, raw)
		}
	}
}
