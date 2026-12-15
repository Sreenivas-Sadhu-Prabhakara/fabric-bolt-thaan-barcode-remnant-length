package bolts

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// A fixed clock, so nothing in the tests depends on the day they are run.
var testNow = time.Date(2026, 12, 15, 10, 30, 0, 0, time.UTC)

func at(days int) time.Time { return testNow.AddDate(0, 0, days) }

func newTestRegister(t *testing.T) *Register {
	t.Helper()
	r := New()
	r.Shop = Shop{Name: "Test Cloth House", Place: "Test", Currency: "INR"}
	return r
}

// receive books a bolt in. mm < 0 means "no starting length recorded".
func receive(t *testing.T, r *Register, code, design, lot string, mm int64, basis LengthBasis, when time.Time) Entry {
	t.Helper()
	e := Entry{
		Kind: KindReceive, BoltCode: code, EventDate: Today(when), Basis: basis, LengthMM: mm,
		Bolt: &BoltDetails{Design: design, ShadeLot: lot, WidthMM: 1118, Rack: "A1", RatePerMetreMinor: 18_000, Supplier: "Mill"},
	}
	saved, err := r.Append(e, when)
	if err != nil {
		t.Fatalf("receive %s: %v", code, err)
	}
	return saved
}

func cut(t *testing.T, r *Register, code string, mm int64, when time.Time) (Entry, error) {
	t.Helper()
	return r.Append(Entry{Kind: KindCut, BoltCode: code, EventDate: Today(when), LengthMM: mm, Ref: "B-1", Customer: "Walk-in"}, when)
}

func mustCut(t *testing.T, r *Register, code string, mm int64, when time.Time) Entry {
	t.Helper()
	e, err := cut(t, r, code, mm, when)
	if err != nil {
		t.Fatalf("cut %s m from %s: %v", FormatMetres(mm), code, err)
	}
	return e
}

func state(t *testing.T, r *Register, code string) *BoltState {
	t.Helper()
	b := r.Replay(Today(testNow)).Bolt(code)
	if b == nil {
		t.Fatalf("bolt %s is not on the register", code)
	}
	return b
}

// ---------- the central derivation ----------

func TestRemainingLengthIsDerivedByReplayingCuts(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-0001", "COTTON POPLIN 44", "L-2208", 30_000, BasisMeasured, at(-20))
	mustCut(t, r, "TH-0001", 2_500, at(-10))
	mustCut(t, r, "TH-0001", 1_200, at(-5))
	mustCut(t, r, "TH-0001", 6_000, at(-1))

	b := state(t, r, "TH-0001")
	if !b.RemainingKnown {
		t.Fatal("the bolt's remaining length should be known")
	}
	if b.RemainingMM != 30_000-2_500-1_200-6_000 {
		t.Fatalf("remaining = %s m, want %s m", FormatMetres(b.RemainingMM), FormatMetres(20_300))
	}
	if b.CutCount != 3 || b.CutTotalMM != 9_700 {
		t.Fatalf("cuts = %d totalling %s m, want 3 totalling 9.700 m", b.CutCount, FormatMetres(b.CutTotalMM))
	}
	// Trap 10: the figure has to say where it came from.
	if !strings.Contains(b.Remaining.Sentence, "20.300") || !strings.Contains(b.Remaining.Sentence, "3 cut(s)") {
		t.Errorf("the derivation sentence must name the figure and the cuts behind it, got %q", b.Remaining.Sentence)
	}
}

func TestNothingStoresTheRemainingLength(t *testing.T) {
	// The serialised register must contain the entries and no derived figure:
	// if a remaining length were stored, a later change to the replay would
	// silently disagree with it.
	r := newTestRegister(t)
	receive(t, r, "TH-0001", "SILK", "S-1", 20_000, BasisMeasured, at(-3))
	mustCut(t, r, "TH-0001", 5_000, at(-1))
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var generic map[string]json.RawMessage
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"remaining", "remainingMM", "bolts", "stock"} {
		if _, found := generic[forbidden]; found {
			t.Errorf("the stored register has a %q field; remaining length is derived, never stored", forbidden)
		}
	}
	if string(generic["nextSeq"]) != "3" {
		t.Errorf("nextSeq = %s, want 3", generic["nextSeq"])
	}
}

// ---------- the physical-impossibility invariant ----------

func TestACutLongerThanTheBoltIsRefusedAndNamesTheDiscrepancy(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-0042", "LINEN 58", "LN-9", 5_400, BasisMeasured, at(-10))

	_, err := cut(t, r, "TH-0042", 8_000, at(0))
	if err == nil {
		t.Fatal("a cut of 8 m against 5.4 m remaining must be refused: cloth that is not on the roll cannot come off it")
	}
	msg := err.Error()
	for _, want := range []string{"TH-0042", "8.000", "5.400", "2.600"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the refusal must name the bolt and the size of the discrepancy; %q is missing from %q", want, msg)
		}
	}
	// And it must not have been recorded, clamped or negated.
	b := state(t, r, "TH-0042")
	if b.RemainingMM != 5_400 {
		t.Errorf("the bolt now reads %s m; a refused cut must leave the register untouched", FormatMetres(b.RemainingMM))
	}
	if len(r.Entries) != 1 {
		t.Errorf("the register holds %d entries; a refused cut must not be appended", len(r.Entries))
	}
}

func TestACutExactlyEqualToTheRemainderIsAllowed(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-0007", "VOILE", "V-1", 5_400, BasisMeasured, at(-10))
	mustCut(t, r, "TH-0007", 5_400, at(0))
	b := state(t, r, "TH-0007")
	if b.RemainingMM != 0 || !b.RemainingKnown {
		t.Fatalf("a bolt cut out exactly should read 0.000 m known, got %s m known=%v", FormatMetres(b.RemainingMM), b.RemainingKnown)
	}
	if len(b.Faults) != 0 {
		t.Fatalf("cutting a bolt out exactly is not a fault: %v", b.Faults)
	}
}

func TestAHandEditedOverCutSurfacesAsAReconciliationFaultNotANegativeLength(t *testing.T) {
	// The register refuses an over-cut, so the only way one can exist is a
	// data file edited outside this tool. Replay must report it loudly and
	// must not produce a negative or a clamped figure.
	r := newTestRegister(t)
	receive(t, r, "TH-0042", "LINEN 58", "LN-9", 5_400, BasisMeasured, at(-10))
	r.Entries = append(r.Entries, Entry{
		Seq: 99, Kind: KindCut, BoltCode: "TH-0042", RecordedAt: testNow,
		EventDate: Today(at(-1)), LengthMM: 8_000,
	})
	r.NextSeq = 100

	p := r.Replay(Today(testNow))
	if len(p.Faults) != 1 {
		t.Fatalf("expected exactly one reconciliation fault, got %d", len(p.Faults))
	}
	f := p.Faults[0]
	if f.Kind != FaultOverCut {
		t.Errorf("fault kind = %q, want %q", f.Kind, FaultOverCut)
	}
	if f.BoltCode != "TH-0042" || f.ShortfallMM != 2_600 {
		t.Errorf("the fault must name the bolt and the shortfall, got %+v", f)
	}
	b := p.Bolt("TH-0042")
	if b.RemainingMM < 0 {
		t.Errorf("remaining went negative (%s m); a negative length is not a state this register holds", FormatMetres(b.RemainingMM))
	}
	if b.RemainingMM != 5_400 {
		t.Errorf("remaining = %s m; an impossible cut must not be applied or clamped to nought", FormatMetres(b.RemainingMM))
	}
	if !strings.Contains(b.Remaining.Sentence, "NOT RECONCILED") {
		t.Errorf("the derivation must say the bolt is not reconciled, got %q", b.Remaining.Sentence)
	}
}

func TestACorrectionThatMakesALaterCutImpossibleIsRefused(t *testing.T) {
	// The subtle case a running total would never catch: correcting an old cut
	// upwards so that a cut recorded afterwards no longer fits.
	r := newTestRegister(t)
	receive(t, r, "TH-0050", "CHIFFON", "C-3", 10_000, BasisMeasured, at(-20))
	first := mustCut(t, r, "TH-0050", 2_000, at(-10))
	mustCut(t, r, "TH-0050", 7_500, at(-5))

	_, err := r.Append(Entry{
		Kind: KindCut, BoltCode: "TH-0050", EventDate: Today(at(-10)), LengthMM: 4_000,
		Supersedes: first.Seq, Note: "bill says 4 m, not 2 m",
	}, testNow)
	if err == nil {
		t.Fatal("a correction that makes a later cut impossible must be refused")
	}
	if !strings.Contains(err.Error(), "TH-0050") {
		t.Errorf("the refusal must name the bolt, got %q", err)
	}
	if got := state(t, r, "TH-0050").RemainingMM; got != 500 {
		t.Errorf("remaining = %s m, want 0.500 m — the refused correction must change nothing", FormatMetres(got))
	}
}

// ---------- unknown is not zero and not full ----------

func TestABoltWithNoStartingLengthReportsThatRatherThanComputingFromZero(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-0100", "KHADI", "K-7", 0, BasisNotRecorded, at(-30))

	b := state(t, r, "TH-0100")
	if b.StartKnown {
		t.Fatal("this bolt has no starting length and must not claim one")
	}
	if b.RemainingKnown {
		t.Fatal("a bolt with no starting length has no remaining length — not nought, not full")
	}
	if b.RemainingMM != 0 {
		t.Fatalf("RemainingMM should stay at its zero value and be read only through RemainingKnown, got %d", b.RemainingMM)
	}
	if !strings.Contains(b.Remaining.Sentence, "NOT KNOWN") {
		t.Errorf("the derivation must say the length is not known, got %q", b.Remaining.Sentence)
	}
	if !strings.Contains(b.Remaining.Sentence, "does NOT mean the bolt is full") {
		t.Errorf("the derivation must say that no cuts recorded is not the same as a full bolt, got %q", b.Remaining.Sentence)
	}
}

func TestCuttingAnUnmeasuredBoltIsRecordedButStillYieldsNoLength(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-0100", "KHADI", "K-7", 0, BasisNotRecorded, at(-30))
	mustCut(t, r, "TH-0100", 3_000, at(-2))
	mustCut(t, r, "TH-0100", 1_500, at(-1))

	b := state(t, r, "TH-0100")
	if b.RemainingKnown {
		t.Fatal("cuts against a bolt of unknown length cannot produce a remaining length")
	}
	if b.CutTotalMM != 4_500 {
		t.Fatalf("the cuts themselves must still be recorded: got %s m", FormatMetres(b.CutTotalMM))
	}
	if !strings.Contains(b.Remaining.Sentence, "4.500") {
		t.Errorf("the derivation should say how much has come off it, got %q", b.Remaining.Sentence)
	}
}

func TestNoCutsRecordedIsNotTheSameAsVerifiedFull(t *testing.T) {
	r := newTestRegister(t)
	// Measured at receipt: verified.
	receive(t, r, "TH-A", "COTTON", "L-1", 30_000, BasisMeasured, at(-5))
	// Supplier's ticket only: NOT verified, however untouched it looks.
	receive(t, r, "TH-B", "COTTON", "L-1", 30_000, BasisSupplierLabel, at(-5))
	// Nothing recorded at all.
	receive(t, r, "TH-C", "COTTON", "L-1", 0, BasisNotRecorded, at(-5))

	a, b, c := state(t, r, "TH-A"), state(t, r, "TH-B"), state(t, r, "TH-C")
	if !a.Verified {
		t.Error("a bolt measured at receipt is verified")
	}
	if b.Verified {
		t.Error("a bolt whose only length is the supplier's ticket is NOT verified, and no number of uneventful days makes it so")
	}
	if c.Verified {
		t.Error("a bolt nobody has measured is not verified")
	}
	if b.RemainingMM != 30_000 || !b.RemainingKnown {
		t.Error("the supplier's figure is still the best figure there is; it is used, and it is labelled")
	}
	if !strings.Contains(b.Remaining.Sentence, "supplier") {
		t.Errorf("the derivation must say the figure is the supplier's, got %q", b.Remaining.Sentence)
	}
	if !strings.Contains(b.Remaining.Sentence, "not the same as the bolt being untouched") {
		t.Errorf("an uncut, unverified bolt must not read as a verified full one, got %q", b.Remaining.Sentence)
	}
	for _, s := range []*BoltState{b, c} {
		if !s.NeedsReverify(r.Settings) {
			t.Errorf("bolt %s has never been measured and should be on the re-measure list", s.Code)
		}
	}
	if a.NeedsReverify(r.Settings) {
		t.Error("a bolt measured five days ago with nothing cut from it does not need re-measuring yet")
	}
}

// ---------- re-measurement is an adjusting entry, never an overwrite ----------

func TestRemeasureIsAnAdjustingEntryThatRecordsTheDrift(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-0200", "RUBIA", "R-4", 30_000, BasisMeasured, at(-60))
	mustCut(t, r, "TH-0200", 10_000, at(-40))
	mustCut(t, r, "TH-0200", 8_000, at(-20))
	// Ledger says 12.000 m. The rule says 11.600 m: 40 cm has gone somewhere.
	if _, err := r.Append(Entry{
		Kind: KindRemeasure, BoltCode: "TH-0200", EventDate: Today(at(-1)),
		LengthMM: 11_600, Reason: "stock-take; cutting loss at the table", By: "Raju",
	}, testNow); err != nil {
		t.Fatal(err)
	}

	b := state(t, r, "TH-0200")
	if b.RemainingMM != 11_600 {
		t.Fatalf("after a re-measure the remaining length is the measured one: got %s m", FormatMetres(b.RemainingMM))
	}
	if len(b.Measurements) != 1 {
		t.Fatalf("expected one measurement, got %d", len(b.Measurements))
	}
	m := b.Measurements[0]
	if !m.DriftKnown || m.DriftMM != 400 {
		t.Errorf("drift = %s m (known=%v), want 0.400 m known — the roll had less than the book said", FormatMetres(m.DriftMM), m.DriftKnown)
	}
	if m.RecordedBeforeMM != 12_000 {
		t.Errorf("the measurement must keep what the ledger said before it: got %s m", FormatMetres(m.RecordedBeforeMM))
	}
	if m.CutSinceLastMM != 18_000 {
		t.Errorf("the drift has to be read against the cloth cut between measurements: got %s m", FormatMetres(m.CutSinceLastMM))
	}
	if m.Reason == "" {
		t.Error("a re-measure without a reason is a silent overwrite by another name")
	}
	// 400 mm over 18 m cut = 2222 mm per 100 m, rounded half up.
	if !b.DriftMeasured || b.DriftPer100MCut != 2_222 {
		t.Errorf("drift per 100 m cut = %d mm (measured=%v), want 2222 mm", b.DriftPer100MCut, b.DriftMeasured)
	}
	// The original entries are all still there.
	if len(r.Entries) != 4 {
		t.Errorf("a re-measure adds an entry, it does not replace any: %d entries", len(r.Entries))
	}
	if b.CutSinceVerifyMM != 0 {
		t.Error("a measurement resets the cloth-cut-since-measure counter")
	}
}

func TestRemeasureNeedsAReason(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-0201", "RUBIA", "R-4", 30_000, BasisMeasured, at(-10))
	_, err := r.Append(Entry{Kind: KindRemeasure, BoltCode: "TH-0201", LengthMM: 29_000}, testNow)
	if err == nil {
		t.Fatal("a re-measure with no reason must be refused")
	}
	if !strings.Contains(err.Error(), "reason") {
		t.Errorf("the refusal should ask for the reason, got %q", err)
	}
}

func TestTheFirstMeasurementOfAnUnmeasuredBoltRevealsNoDrift(t *testing.T) {
	// Reporting nought drift here would be a fabrication: there was never a
	// figure to be wrong.
	r := newTestRegister(t)
	receive(t, r, "TH-0300", "KHADI", "K-7", 0, BasisNotRecorded, at(-30))
	mustCut(t, r, "TH-0300", 2_000, at(-10))
	if _, err := r.Append(Entry{
		Kind: KindRemeasure, BoltCode: "TH-0300", EventDate: Today(at(-1)),
		LengthMM: 17_250, Reason: "first measurement since it came in",
	}, testNow); err != nil {
		t.Fatal(err)
	}
	b := state(t, r, "TH-0300")
	if !b.RemainingKnown || b.RemainingMM != 17_250 {
		t.Fatalf("the measurement establishes the length: got %s m known=%v", FormatMetres(b.RemainingMM), b.RemainingKnown)
	}
	if b.Measurements[0].DriftKnown {
		t.Error("there was no earlier figure, so there is no drift to report")
	}
	if b.DriftMeasured {
		t.Error("the bolt must not claim a measured drift")
	}
	if !b.Verified {
		t.Error("a measured bolt is verified")
	}
}

// ---------- append-only ----------

func TestCorrectionsSupersedeRatherThanEdit(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-0400", "DENIM", "D-2", 40_000, BasisMeasured, at(-10))
	wrong := mustCut(t, r, "TH-0400", 12_000, at(-5))

	fixed, err := r.Append(Entry{
		Kind: KindCut, BoltCode: "TH-0400", EventDate: Today(at(-5)), LengthMM: 1_200,
		Supersedes: wrong.Seq, Note: "a decimal place; the bill says 1.2 m",
	}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	p := r.Replay(Today(testNow))
	b := p.Bolt("TH-0400")
	if b.RemainingMM != 38_800 {
		t.Fatalf("remaining = %s m, want 38.800 m", FormatMetres(b.RemainingMM))
	}
	if by, dead := p.SupersededBy(wrong.Seq); !dead || by != fixed.Seq {
		t.Errorf("entry %d should be marked superseded by %d", wrong.Seq, fixed.Seq)
	}
	// The wrong entry is still in the ledger, visible and flagged.
	lines := r.Ledger(p, "TH-0400", false)
	if len(lines) != 3 {
		t.Fatalf("the ledger must still hold all three entries, got %d", len(lines))
	}
	if !lines[1].Dead || lines[1].SupersededBy != fixed.Seq {
		t.Error("the superseded entry must be shown and flagged, not removed")
	}
	if b.CutCount != 1 || b.CutTotalMM != 1_200 {
		t.Errorf("the replay must count the correction, not the original: %d cut(s) totalling %s m", b.CutCount, FormatMetres(b.CutTotalMM))
	}
}

func TestACorrectionCannotForkOrCrossBolts(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-A", "DENIM", "D-2", 40_000, BasisMeasured, at(-10))
	receive(t, r, "TH-B", "DENIM", "D-2", 40_000, BasisMeasured, at(-10))
	first := mustCut(t, r, "TH-A", 1_000, at(-5))
	fixed, err := r.Append(Entry{Kind: KindCut, BoltCode: "TH-A", LengthMM: 1_100, Supersedes: first.Seq}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Append(Entry{Kind: KindCut, BoltCode: "TH-A", LengthMM: 1_200, Supersedes: first.Seq}, testNow); err == nil {
		t.Error("an entry that has already been corrected cannot be corrected again; corrections chain forward")
	}
	if _, err := r.Append(Entry{Kind: KindCut, BoltCode: "TH-B", LengthMM: 1_200, Supersedes: fixed.Seq}, testNow); err == nil {
		t.Error("a correction cannot point at an entry about a different bolt")
	}
	if _, err := r.Append(Entry{Kind: KindCut, BoltCode: "TH-A", LengthMM: 1_200, Supersedes: 9999}, testNow); err == nil {
		t.Error("a correction cannot point at an entry that does not exist")
	}
	if _, err := r.Append(Entry{Kind: KindRemeasure, BoltCode: "TH-A", LengthMM: 1_200, Reason: "x", Supersedes: fixed.Seq}, testNow); err == nil {
		t.Error("a correction replaces an entry with the same kind of entry")
	}
}

func TestEventDateAndRecordingTimeAreSeparateAndTheFutureIsRefused(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-0500", "TWILL", "T-1", 20_000, BasisMeasured, at(-10))

	// Written up the next morning for yesterday's cut: allowed, and the gap
	// is recorded.
	if _, err := r.Append(Entry{Kind: KindCut, BoltCode: "TH-0500", EventDate: Today(at(-1)), LengthMM: 2_000}, testNow); err != nil {
		t.Fatal(err)
	}
	p := r.Replay(Today(testNow))
	lines := r.Ledger(p, "TH-0500", false)
	last := lines[len(lines)-1]
	if last.RecordedDays != 1 {
		t.Errorf("the ledger must show the entry was recorded %d day(s) after the asserted event, got %d", 1, last.RecordedDays)
	}
	if last.EventDate.String() == DateOf(last.RecordedAt).String() {
		t.Error("the asserted event date and the recording time are different facts and must stay different fields")
	}

	// Tomorrow's cut: refused.
	if _, err := r.Append(Entry{Kind: KindCut, BoltCode: "TH-0500", EventDate: Today(at(1)), LengthMM: 1_000}, testNow); err == nil {
		t.Error("a cut dated in the future must be refused")
	}
	// Four months ago: refused, with an explanation.
	if _, err := r.Append(Entry{Kind: KindCut, BoltCode: "TH-0500", EventDate: Today(at(-120)), LengthMM: 1_000}, testNow); err == nil {
		t.Error("an event date months in the past must be refused rather than presented as a contemporaneous record")
	}
}

func TestReplayFollowsRecordingOrderNotEventDate(t *testing.T) {
	// A cut entered late must not insert itself into the middle of the history
	// and change what the figures in between meant.
	r := newTestRegister(t)
	receive(t, r, "TH-0600", "SATEEN", "S-9", 10_000, BasisMeasured, at(-10))
	mustCut(t, r, "TH-0600", 9_000, at(-2))
	// Now somebody remembers a 2 m cut from five days ago. It cannot fit, and
	// the register says so rather than quietly reordering history.
	_, err := r.Append(Entry{Kind: KindCut, BoltCode: "TH-0600", EventDate: Today(at(-5)), LengthMM: 2_000}, testNow)
	if err == nil {
		t.Fatal("a late-entered cut that does not fit must be refused like any other")
	}
	if !strings.Contains(err.Error(), "1.000") {
		t.Errorf("the refusal should state what was actually left, got %q", err)
	}
}

// ---------- identity ----------

func TestAScanThatFindsNothingIsLoud(t *testing.T) {
	r := newTestRegister(t)
	_, err := cut(t, r, "TH-9999", 1_000, testNow)
	if err == nil {
		t.Fatal("a cut against a bolt that was never received must be refused")
	}
	for _, want := range []string{"TH-9999", "not an empty bolt"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal must say the bolt is unknown rather than empty; %q missing from %q", want, err)
		}
	}
}

func TestTwoRollsCannotShareABarcode(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-0700", "CREPE", "CR-1", 20_000, BasisMeasured, at(-10))
	_, err := r.Append(Entry{
		Kind: KindReceive, BoltCode: " th-0700 ", EventDate: Today(testNow), Basis: BasisMeasured, LengthMM: 25_000,
		Bolt: &BoltDetails{Design: "CREPE", ShadeLot: "CR-2", WidthMM: 1118},
	}, testNow)
	if err == nil {
		t.Fatal("a second bolt with the same code (however typed) must be refused")
	}
	if !strings.Contains(err.Error(), "already on the register") {
		t.Errorf("the refusal should say the code is taken, got %q", err)
	}
}

func TestBoltCodesAreNormalisedSoAScanAndATypedCodeAgree(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, " th-0800 ", "CREPE", "CR-1", 20_000, BasisMeasured, at(-10))
	if state(t, r, "TH-0800").Code != "TH-0800" {
		t.Fatal("the code should be stored canonically")
	}
	mustCut(t, r, "th-0800", 1_000, testNow)
	if got := state(t, r, "TH-0800").RemainingMM; got != 19_000 {
		t.Fatalf("a lower-case scan must reach the same bolt: %s m", FormatMetres(got))
	}
	for _, bad := range []string{"", "TH 0800!", strings.Repeat("X", 25), "TH–0800"} {
		if err := CheckCode(NormaliseCode(bad)); err == nil {
			t.Errorf("%q should not be a valid bolt code", bad)
		}
	}
}

func TestAReceiveNeedsADesignAndAShadeLot(t *testing.T) {
	r := newTestRegister(t)
	base := func() Entry {
		return Entry{Kind: KindReceive, BoltCode: "TH-0900", Basis: BasisMeasured, LengthMM: 10_000,
			Bolt: &BoltDetails{Design: "COTTON", ShadeLot: "L-1", WidthMM: 1118}}
	}
	e := base()
	e.Bolt.ShadeLot = ""
	if _, err := r.Append(e, testNow); err == nil {
		t.Error("a bolt with no shade lot must be refused: the lot is what decides whether two bolts' cloth matches")
	} else if !strings.Contains(err.Error(), UnmarkedLot) {
		t.Errorf("the refusal should offer UNMARKED as the honest answer, got %q", err)
	}
	e = base()
	e.Bolt.Design = ""
	if _, err := r.Append(e, testNow); err == nil {
		t.Error("a bolt with no design must be refused")
	}
	e = base()
	e.Bolt.WidthMM = 0
	if _, err := r.Append(e, testNow); err == nil {
		t.Error("a bolt with no width must be refused")
	}
	e = base()
	e.LengthMM = 0
	if _, err := r.Append(e, testNow); err == nil {
		t.Error("a starting length of nought on a measured basis must be refused, not recorded as an empty bolt")
	}
}

func TestRelocateMovesTheBoltWithoutTouchingItsLength(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-1000", "GEORGETTE", "G-1", 15_000, BasisMeasured, at(-10))
	if _, err := r.Append(Entry{Kind: KindRelocate, BoltCode: "TH-1000", Rack: "C7-top"}, testNow); err != nil {
		t.Fatal(err)
	}
	b := state(t, r, "TH-1000")
	if b.Rack != "C7-top" {
		t.Errorf("rack = %q, want C7-top", b.Rack)
	}
	if b.RemainingMM != 15_000 {
		t.Error("moving a bolt does not change its length")
	}
}

func TestNormaliseDoesNotRenumberOrReorderEntries(t *testing.T) {
	r := newTestRegister(t)
	receive(t, r, "TH-1100", "LAWN", "LW-1", 10_000, BasisMeasured, at(-10))
	mustCut(t, r, "TH-1100", 1_000, at(-5))
	before := append([]Entry{}, r.Entries...)
	r.Normalise()
	if len(r.Entries) != len(before) {
		t.Fatal("Normalise must not add or drop entries")
	}
	for i := range before {
		if r.Entries[i].Seq != before[i].Seq || r.Entries[i].Kind != before[i].Kind {
			t.Fatalf("Normalise reordered or renumbered entry %d", i)
		}
	}
}
