package bolts

import (
	"strings"
	"testing"
)

// The shade-lot tests. This is the domain insight of the whole tool, and the
// expensive bug is the one where a customer is told there are twenty metres
// because two rolls of twelve add up, when the rolls came out of different dye
// baths and the garment made from them has a visible step in it.

func lotRegister(t *testing.T) *Register {
	t.Helper()
	r := newTestRegister(t)
	// One design, three dye lots, five bolts.
	receive(t, r, "TH-01", "COTTON POPLIN 44", "L-2208", 12_000, BasisMeasured, at(-40))
	receive(t, r, "TH-02", "COTTON POPLIN 44", "L-2208", 9_000, BasisMeasured, at(-40))
	receive(t, r, "TH-03", "COTTON POPLIN 44", "L-2301", 14_000, BasisMeasured, at(-20))
	receive(t, r, "TH-04", "COTTON POPLIN 44", "L-2301", 3_000, BasisMeasured, at(-20))
	receive(t, r, "TH-05", "COTTON POPLIN 44", "L-2409", 25_000, BasisMeasured, at(-5))
	return r
}

func TestAvailabilityNeverAddsLengthsAcrossShadeLots(t *testing.T) {
	r := lotRegister(t)
	p := r.Replay(Today(testNow))
	// 63 m of this design is on the rack. The most matching cloth available is
	// 25 m, in lot L-2409.
	ans := p.Available(r.Settings, "COTTON POPLIN 44", "", 30_000)

	if ans.Outcome != OutcomeSpansLots {
		t.Fatalf("30 m can only be made up by mixing lots; outcome = %q", ans.Outcome)
	}
	if ans.BestLotMM != 25_000 {
		t.Errorf("the most any one lot can give is 25.000 m, got %s m", FormatMetres(ans.BestLotMM))
	}
	if len(ans.Lots) != 3 {
		t.Fatalf("expected three lots kept apart, got %d", len(ans.Lots))
	}
	totals := map[string]int64{}
	for _, lot := range ans.Lots {
		totals[lot.ShadeLot] = lot.TotalMM
	}
	if totals["L-2208"] != 21_000 || totals["L-2301"] != 17_000 || totals["L-2409"] != 25_000 {
		t.Errorf("per-lot totals are wrong: %v", totals)
	}
	// There must be no field anywhere in the answer that sums the lots as
	// though they were one piece.
	if ans.BestLotMM == 63_000 {
		t.Error("the answer must never present the cross-lot sum as an available length")
	}
	if ans.PlanLots < 2 {
		t.Error("the plan has to admit how many lots it draws on")
	}
}

func TestSpanningLotsWarnsAboutTheShadeStepInTermsTheCounterCanRepeat(t *testing.T) {
	r := lotRegister(t)
	p := r.Replay(Today(testNow))
	ans := p.Available(r.Settings, "COTTON POPLIN 44", "", 30_000)

	if len(ans.Warnings) == 0 {
		t.Fatal("mixing lots must warn")
	}
	first := ans.Warnings[0]
	for _, want := range []string{"SHADE STEP", "does not match", "before you cut", "25.000"} {
		if !strings.Contains(first, want) {
			t.Errorf("the warning must be usable at the counter; %q missing from %q", want, first)
		}
	}
}

func TestOneBoltIsPreferredAndTheShortestCoveringBoltIsChosen(t *testing.T) {
	r := lotRegister(t)
	p := r.Replay(Today(testNow))
	// 8 m: TH-02 (9 m), TH-01 (12 m), TH-03 (14 m) and TH-05 (25 m) all cover
	// it. The shortest that covers must be chosen, so the long rolls stay
	// whole and the short ends get used up.
	ans := p.Available(r.Settings, "COTTON POPLIN 44", "", 8_000)
	if ans.Outcome != OutcomeOneBolt {
		t.Fatalf("outcome = %q, want one-bolt", ans.Outcome)
	}
	if len(ans.Plan) != 1 || ans.Plan[0].Code != "TH-02" {
		t.Fatalf("plan = %+v, want the 9.000 m bolt TH-02", ans.Plan)
	}
	if ans.Plan[0].TakeMM != 8_000 || ans.Plan[0].LeavesMM != 1_000 {
		t.Errorf("the plan must say what to cut and what it leaves: %+v", ans.Plan[0])
	}
	if !ans.Plan[0].LeavesRemnant {
		t.Error("a 1.000 m leftover at the default 1.000 m threshold is a remnant and should be flagged while the customer is still at the counter")
	}
}

func TestOneLotAcrossSeveralBoltsIsDistinguishedFromOneBolt(t *testing.T) {
	r := lotRegister(t)
	p := r.Replay(Today(testNow))
	// 16 m of L-2208 specifically: 12 + 9 = 21 m in that lot, but no single
	// bolt covers 16 m. Same shade, two pieces.
	ans := p.Available(r.Settings, "COTTON POPLIN 44", "L-2208", 16_000)
	if ans.Outcome != OutcomeOneLot {
		t.Fatalf("outcome = %q, want one-lot", ans.Outcome)
	}
	if len(ans.Plan) != 2 {
		t.Fatalf("expected two pieces, got %d", len(ans.Plan))
	}
	if ans.Plan[0].Code != "TH-01" || ans.Plan[0].TakeMM != 12_000 || ans.Plan[1].TakeMM != 4_000 {
		t.Errorf("inside a lot, take the longest first so there are fewest joins: %+v", ans.Plan)
	}
	if ans.PlanLots != 1 {
		t.Error("this plan is within one lot and must say so")
	}
	joined := strings.Join(ans.Warnings, " ")
	for _, want := range []string{"SAME dye lot", "separate pieces", "continuous"} {
		if !strings.Contains(joined, want) {
			t.Errorf("the customer has to be told the cloth comes in pieces; %q missing from %q", want, joined)
		}
	}
}

func TestAShortfallIsStatedAsAShortfall(t *testing.T) {
	r := lotRegister(t)
	p := r.Replay(Today(testNow))
	ans := p.Available(r.Settings, "COTTON POPLIN 44", "", 100_000)
	if ans.Outcome != OutcomeShort {
		t.Fatalf("outcome = %q, want short", ans.Outcome)
	}
	if ans.ShortfallMM != 37_000 {
		t.Errorf("shortfall = %s m, want 37.000 m", FormatMetres(ans.ShortfallMM))
	}
}

func TestAnUnmarkedBoltMatchesNothingIncludingOtherUnmarkedBolts(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-A", "MULL", UnmarkedLot, 12_000, BasisMeasured, at(-10))
	receive(t, r, "TH-B", "MULL", UnmarkedLot, 12_000, BasisMeasured, at(-10))
	p := r.Replay(Today(testNow))

	a, b := p.Bolt("TH-A"), p.Bolt("TH-B")
	if a.Interchangeable(b) {
		t.Fatal("two bolts with no lot marking are not known to match; treating \"we do not know\" as \"they match\" is how a shade step reaches a customer")
	}
	ans := p.Available(r.Settings, "MULL", "", 20_000)
	if ans.Outcome != OutcomeSpansLots {
		t.Fatalf("20 m across two unmarked bolts is a lot-spanning answer, got %q", ans.Outcome)
	}
	if len(ans.Lots) != 2 {
		t.Fatalf("each unmarked bolt is its own lot: got %d lots", len(ans.Lots))
	}
	joined := strings.Join(ans.Warnings, " ")
	if !strings.Contains(joined, "no dye lot marking") {
		t.Errorf("the answer must explain why the unmarked bolts are kept apart, got %q", joined)
	}
}

func TestUnmeasuredBoltsAreNeverCountedAsAvailableAndAreNeverSilent(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-A", "TUSSAR", "T-1", 5_000, BasisMeasured, at(-10))
	receive(t, r, "TH-B", "TUSSAR", "T-1", 0, BasisNotRecorded, at(-10))
	p := r.Replay(Today(testNow))

	ans := p.Available(r.Settings, "TUSSAR", "", 20_000)
	if ans.Outcome != OutcomeShort {
		t.Fatalf("outcome = %q: the unmeasured bolt cannot make up the length", ans.Outcome)
	}
	if len(ans.Unmeasured) != 1 || ans.Unmeasured[0] != "TH-B" {
		t.Fatalf("the unmeasured bolt must be named: %v", ans.Unmeasured)
	}
	joined := strings.Join(ans.Warnings, " ")
	for _, want := range []string{"NOT counted", "not empty", "TH-B"} {
		if !strings.Contains(joined, want) {
			t.Errorf("an answer that quietly omits a bolt the shop owns is the dangerous kind; %q missing from %q", want, joined)
		}
	}
	// And the figures that are given must say what they came from.
	if !strings.Contains(ans.Basis, "TH-A") || !strings.Contains(ans.Basis, "Excluded as unmeasured") {
		t.Errorf("the basis must name the bolts counted and the bolts excluded, got %q", ans.Basis)
	}
}

func TestUnreconciledBoltsAreExcludedAndNamed(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-A", "CAMBRIC", "C-1", 5_000, BasisMeasured, at(-10))
	r.Entries = append(r.Entries, Entry{Seq: 50, Kind: KindCut, BoltCode: "TH-A", RecordedAt: testNow, EventDate: Today(at(-1)), LengthMM: 9_000})
	p := r.Replay(Today(testNow))

	ans := p.Available(r.Settings, "CAMBRIC", "", 1_000)
	if len(ans.Unreconciled) != 1 {
		t.Fatalf("the unreconciled bolt must be reported: %+v", ans)
	}
	if ans.Outcome != OutcomeShort && ans.Outcome != OutcomeUnknown {
		t.Errorf("a bolt whose ledger does not reconcile cannot be offered to a customer; outcome = %q", ans.Outcome)
	}
	if !strings.Contains(strings.Join(ans.Warnings, " "), "does not reconcile") {
		t.Error("the answer must say why the bolt was left out")
	}
}

func TestAnUnverifiedBoltIsOfferedButFlagged(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-A", "SUITING", "S-1", 30_000, BasisSupplierLabel, at(-10))
	p := r.Replay(Today(testNow))
	ans := p.Available(r.Settings, "SUITING", "", 20_000)
	if ans.Outcome != OutcomeOneBolt {
		t.Fatalf("the supplier's figure is still the best figure there is; outcome = %q", ans.Outcome)
	}
	if ans.Lots[0].AllVerified {
		t.Error("the lot must be marked as resting on an unverified length")
	}
	if !strings.Contains(strings.Join(ans.Warnings, " "), "never been measured") {
		t.Error("a promise resting on the supplier's ticket must say so")
	}
}

func TestAskingForNothingListsWhatIsOnTheRackWithoutAVerdict(t *testing.T) {
	r := lotRegister(t)
	p := r.Replay(Today(testNow))
	ans := p.Available(r.Settings, "COTTON POPLIN 44", "", 0)
	if len(ans.Lots) != 3 {
		t.Fatalf("expected three lots, got %d", len(ans.Lots))
	}
	if !strings.Contains(strings.Join(ans.Warnings, " "), "must not be added together") {
		t.Error("a list of lots must say the totals are kept apart on purpose")
	}
}

func TestAskingAboutADesignTheRegisterDoesNotHoldSaysSoPlainly(t *testing.T) {
	r := lotRegister(t)
	p := r.Replay(Today(testNow))
	ans := p.Available(r.Settings, "SOMETHING ELSE", "", 5_000)
	if ans.Outcome != OutcomeShort {
		t.Fatalf("outcome = %q", ans.Outcome)
	}
	if !strings.Contains(ans.Basis, "not what the rack holds") {
		t.Errorf("an empty answer must say it is an answer about the register, not about the rack: %q", ans.Basis)
	}
}

func TestDesignsIndexesLotsForThePickers(t *testing.T) {
	r := lotRegister(t)
	p := r.Replay(Today(testNow))
	designs := p.Designs()
	if len(designs) != 1 || designs[0].Bolts != 5 {
		t.Fatalf("expected one design with five bolts, got %+v", designs)
	}
	if len(designs[0].Lots) != 3 {
		t.Fatalf("expected three lots, got %v", designs[0].Lots)
	}
}

func TestCutsReduceWhatIsAvailableInThatLotOnly(t *testing.T) {
	r := lotRegister(t)
	mustCut(t, r, "TH-05", 24_000, at(-1))
	p := r.Replay(Today(testNow))
	ans := p.Available(r.Settings, "COTTON POPLIN 44", "", 20_000)
	// L-2409 is down to 1 m; L-2208 at 21 m is now the best lot and covers it
	// across two bolts.
	if ans.BestLotMM != 21_000 {
		t.Fatalf("best lot = %s m, want 21.000 m", FormatMetres(ans.BestLotMM))
	}
	if ans.Outcome != OutcomeOneLot {
		t.Fatalf("outcome = %q, want one-lot", ans.Outcome)
	}
}
