package bolts

import (
	"fmt"
	"sort"
	"strings"
)

// The reports. Every figure in here carries what it was derived from, and
// every one of them keeps three kinds of bolt apart rather than averaging them
// into a number that looks complete:
//
//   - bolts whose length has been measured by this shop,
//   - bolts whose length is the supplier's figure and nothing more,
//   - bolts whose length nobody knows at all.
//
// A stock valuation that quietly treats the third kind as nought is wrong by
// however much cloth is on those rolls, and it is wrong in the direction that
// makes the shop think it is poorer than it is. One that treats them as full
// is wrong the other way. The only honest thing to do is count them
// separately, say so on the face of the report, and name the bolts.

// A StockRow is one bolt on the stock sheet.
type StockRow struct {
	*BoltState
	ValueMinor int64 `json:"valueMinor"`
	// ValueText is the same figure as major units with two decimals. It is
	// here so the interface never divides a money figure by a hundred: a
	// browser would do that in a double.
	ValueText     string `json:"valueText"`
	ValueKnown    bool   `json:"valueKnown"`
	ValueSentence string `json:"valueSentence"`
	NeedsMeasure  bool   `json:"needsMeasure"`
}

// Valuation is the money side of the stock sheet.
//
// The rounding rule, stated here and on the face of the report: each bolt's
// value is length_mm × rate_per_metre ÷ 1000, rounded HALF UP to the nearest
// minor unit, and the total is the sum of the rounded bolt values — not the
// rounding of an unrounded total. Rounding each bolt is what a stock sheet
// does, because each line is a line somebody reads; it means the total can
// differ from the "true" product by a fraction of a minor unit per bolt, which
// is stated rather than hidden.
type Valuation struct {
	Currency string `json:"currency"`

	MeasuredBolts int   `json:"measuredBolts"`
	MeasuredMM    int64 `json:"measuredMM"`
	MeasuredMinor int64 `json:"measuredMinor"`

	SupplierFigureBolts int   `json:"supplierFigureBolts"`
	SupplierFigureMM    int64 `json:"supplierFigureMM"`
	SupplierFigureMinor int64 `json:"supplierFigureMinor"`

	// UnknownBolts are the rolls with no length at all. They have no value in
	// this report because no value can be computed, NOT because they are
	// empty.
	UnknownBolts int      `json:"unknownBolts"`
	UnknownCodes []string `json:"unknownCodes"`
	FaultedBolts int      `json:"faultedBolts"`
	FaultedCodes []string `json:"faultedCodes"`
	NoRateBolts  int      `json:"noRateBolts"`
	NoRateCodes  []string `json:"noRateCodes"`
	TotalMinor   int64    `json:"totalMinor"`
	TotalMM      int64    `json:"totalMM"`
	RoundingRule string   `json:"roundingRule"`
	// The same money figures as text, so the interface formats no money at
	// all: a browser would divide by a hundred in a double.
	TotalText          string `json:"totalText"`
	MeasuredText       string `json:"measuredText"`
	SupplierFigureText string `json:"supplierFigureText"`
	Caveat             string `json:"caveat"`
}

// StockSheet is every bolt with its derived length and value, worst first:
// unreconciled bolts, then unmeasured ones, then the rest by remaining length.
func (p *Replayed) StockSheet(settings Settings, currency string) ([]StockRow, Valuation) {
	rows := make([]StockRow, 0, len(p.Order))
	val := Valuation{
		Currency:     currency,
		UnknownCodes: []string{}, FaultedCodes: []string{}, NoRateCodes: []string{},
		RoundingRule: "Each bolt: length in mm × rate per metre in minor units ÷ 1000, rounded half up to the nearest paise/centavo. The total is the sum of the rounded bolt values.",
	}
	for _, b := range p.List() {
		row := StockRow{BoltState: b, NeedsMeasure: b.NeedsReverify(settings)}
		switch {
		case len(b.Faults) > 0:
			val.FaultedBolts++
			val.FaultedCodes = append(val.FaultedCodes, b.Code)
			row.ValueSentence = "No value: this bolt's ledger does not reconcile. " + b.Faults[0].Message
		case !b.RemainingKnown:
			val.UnknownBolts++
			val.UnknownCodes = append(val.UnknownCodes, b.Code)
			row.ValueSentence = "No value: the length of this bolt is not known, so there is nothing to multiply by the rate. This is not a value of nought."
		case b.RatePerMetreMinor <= 0:
			val.NoRateBolts++
			val.NoRateCodes = append(val.NoRateCodes, b.Code)
			val.TotalMM += b.RemainingMM
			row.ValueSentence = fmt.Sprintf("No value: %s m is on this bolt but no rate per metre was recorded for it.", FormatMetres(b.RemainingMM))
		default:
			row.ValueMinor = ValueMinor(b.RemainingMM, b.RatePerMetreMinor)
			row.ValueText = FormatMinor(row.ValueMinor)
			row.ValueKnown = true
			val.TotalMinor += row.ValueMinor
			val.TotalMM += b.RemainingMM
			if b.Verified {
				val.MeasuredBolts++
				val.MeasuredMM += b.RemainingMM
				val.MeasuredMinor += row.ValueMinor
			} else {
				val.SupplierFigureBolts++
				val.SupplierFigureMM += b.RemainingMM
				val.SupplierFigureMinor += row.ValueMinor
			}
			row.ValueSentence = fmt.Sprintf("%s m × %s per metre = %s, rounded half up. Length: %s",
				FormatMetres(b.RemainingMM), FormatMinor(b.RatePerMetreMinor), FormatMinor(row.ValueMinor), b.Remaining.Sentence)
		}
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		ia, ja := rank(rows[i]), rank(rows[j])
		if ia != ja {
			return ia < ja
		}
		return rows[i].RemainingMM < rows[j].RemainingMM
	})
	val.TotalText = FormatMinor(val.TotalMinor)
	val.MeasuredText = FormatMinor(val.MeasuredMinor)
	val.SupplierFigureText = FormatMinor(val.SupplierFigureMinor)
	val.Caveat = valuationCaveat(val)
	return rows, val
}

// rank puts the rows that need a human first.
func rank(r StockRow) int {
	switch {
	case len(r.Faults) > 0:
		return 0
	case !r.RemainingKnown:
		return 1
	case r.Remnant:
		return 2
	case !r.Verified:
		return 3
	default:
		return 4
	}
}

func valuationCaveat(v Valuation) string {
	parts := []string{}
	if v.SupplierFigureBolts > 0 {
		parts = append(parts, fmt.Sprintf(
			"%s of that (%s m on %d bolt(s)) rests on lengths this shop has never measured — the supplier's ticket figure, less what has been cut since",
			FormatMinor(v.SupplierFigureMinor), FormatMetres(v.SupplierFigureMM), v.SupplierFigureBolts))
	}
	if v.UnknownBolts > 0 {
		parts = append(parts, fmt.Sprintf(
			"%d bolt(s) are NOT in this total at all because their length is unknown (%s) — they hold cloth, and this figure understates the stock by whatever is on them",
			v.UnknownBolts, strings.Join(v.UnknownCodes, ", ")))
	}
	if v.FaultedBolts > 0 {
		parts = append(parts, fmt.Sprintf(
			"%d bolt(s) are excluded because their ledger does not reconcile (%s)",
			v.FaultedBolts, strings.Join(v.FaultedCodes, ", ")))
	}
	if v.NoRateBolts > 0 {
		parts = append(parts, fmt.Sprintf(
			"%d bolt(s) hold cloth but have no rate per metre recorded, so their cloth is in the metre total and not in the money total (%s)",
			v.NoRateBolts, strings.Join(v.NoRateCodes, ", ")))
	}
	if len(parts) == 0 {
		return fmt.Sprintf("Every bolt in this total has been measured by this shop. %s m valued at %s.", FormatMetres(v.TotalMM), FormatMinor(v.TotalMinor))
	}
	return strings.ToUpper(string(parts[0][0])) + parts[0][1:] + ". " + strings.Join(parts[1:], ". ") + "."
}

// ---------- remnants ----------

// Remnants are the short pieces: at or below the shop's threshold, with cloth
// still on them. They are listed shortest first, because the shortest is the
// one most likely to become unsellable.
//
// Bolts whose length is unknown are returned separately and are NEVER in the
// remnant list, however likely it is that some of them are short. A list
// headed "remnants to clear" that silently omits the unmeasured rolls reads as
// though the shop has none, and that is the failure mode this catalogue's
// brief calls the most dangerous one there is.
type RemnantReport struct {
	ThresholdMM   int64      `json:"thresholdMM"`
	Pieces        []StockRow `json:"pieces"`
	TotalMM       int64      `json:"totalMM"`
	TotalMinor    int64      `json:"totalMinor"`
	UnknownCodes  []string   `json:"unknownCodes"`
	ExhaustedCode []string   `json:"exhaustedCodes"`
	Note          string     `json:"note"`
}

// Remnants builds the short-ends list.
func (p *Replayed) Remnants(settings Settings, currency string) RemnantReport {
	rows, _ := p.StockSheet(settings, currency)
	// Every list is created empty rather than left nil. A nil slice encodes as
	// JSON null, and a client that reads null where it expected a list either
	// crashes or — worse — treats it as "nothing to report". An empty remnant
	// list and a broken remnant list must not look the same.
	out := RemnantReport{
		ThresholdMM: settings.RemnantThresholdMM,
		Pieces:      []StockRow{}, UnknownCodes: []string{}, ExhaustedCode: []string{},
	}
	for _, row := range rows {
		switch {
		case len(row.Faults) > 0:
			continue
		case !row.RemainingKnown:
			out.UnknownCodes = append(out.UnknownCodes, row.Code)
		case row.RemainingMM == 0:
			out.ExhaustedCode = append(out.ExhaustedCode, row.Code)
		case row.Remnant:
			out.Pieces = append(out.Pieces, row)
			out.TotalMM += row.RemainingMM
			out.TotalMinor += row.ValueMinor
		}
	}
	sort.SliceStable(out.Pieces, func(i, j int) bool { return out.Pieces[i].RemainingMM < out.Pieces[j].RemainingMM })
	sort.Strings(out.UnknownCodes)
	out.Note = fmt.Sprintf("%d piece(s) at or under %s m, %s m in all.", len(out.Pieces), FormatMetres(settings.RemnantThresholdMM), FormatMetres(out.TotalMM))
	if len(out.UnknownCodes) > 0 {
		out.Note += fmt.Sprintf(" %d bolt(s) could not be assessed because their length is unknown: %s. Some of them may well be remnants; this list cannot say.",
			len(out.UnknownCodes), strings.Join(out.UnknownCodes, ", "))
	}
	return out
}

// ---------- movement and reorder ----------

// A MovementRow is one design's movement over the window.
type MovementRow struct {
	Design string `json:"design"`
	// CutMM is the cloth cut in the window, from the cut entries' event dates.
	CutMM    int64 `json:"cutMM"`
	CutCount int   `json:"cutCount"`
	// StockMM is what is left across every measured bolt of the design. It is
	// a sum across dye lots and is labelled as such everywhere it is shown:
	// for reordering, the lots do add up, because the question is how much
	// cloth of this design to buy, not whether a particular customer can be
	// served from one lot.
	StockMM     int64 `json:"stockMM"`
	Lots        int   `json:"lots"`
	UnknownBolt int   `json:"unknownBolts"`
	// CoverDays is how many days the remaining stock lasts at the window's
	// rate of cutting, rounded down. Known is false when nothing moved in the
	// window — a design with no movement has no rate, and a cover of "forever"
	// or of nought would both be inventions.
	CoverDays  int    `json:"coverDays"`
	CoverKnown bool   `json:"coverKnown"`
	Note       string `json:"note"`
}

// Movement reports what is selling, over the window ending on the replay date.
//
// Note what it is derived from: the cut entries' EVENT DATES, which are what
// the counter asserted, not the recording times. A shop that writes up three
// days of cuts on a Friday would otherwise show a Friday spike, and the
// reorder decision taken from it would be wrong.
func (p *Replayed) Movement(settings Settings, windowDays int) []MovementRow {
	if windowDays <= 0 {
		windowDays = settings.MovementWindowDays
	}
	from := p.AsOf.AddDays(-windowDays + 1)
	byDesign := map[string]*MovementRow{}
	lots := map[string]map[string]bool{}

	for _, b := range p.List() {
		row := byDesign[b.Design]
		if row == nil {
			row = &MovementRow{Design: b.Design}
			byDesign[b.Design] = row
			lots[b.Design] = map[string]bool{}
		}
		lots[b.Design][b.ShadeLot] = true
		if len(b.Faults) > 0 || !b.RemainingKnown {
			row.UnknownBolt++
			continue
		}
		row.StockMM += b.RemainingMM
	}
	return p.foldCuts(byDesign, lots, from, windowDays)
}

// foldCuts adds the window's cuts to the designs and works out the cover.
// Separated only to keep Movement readable.
func (p *Replayed) foldCuts(byDesign map[string]*MovementRow, lots map[string]map[string]bool, from Date, windowDays int) []MovementRow {
	for _, b := range p.List() {
		row := byDesign[b.Design]
		if row == nil {
			continue
		}
		for _, m := range b.cutsInWindow(from, p.AsOf) {
			row.CutMM += m
			row.CutCount++
		}
	}
	out := make([]MovementRow, 0, len(byDesign))
	for design, row := range byDesign {
		row.Lots = len(lots[design])
		if row.CutMM > 0 {
			// Whole days of cover, rounded down: stock ÷ (cut per day).
			row.CoverDays = int(row.StockMM * int64(windowDays) / row.CutMM)
			row.CoverKnown = true
			row.Note = fmt.Sprintf("%s m cut in %d days across %d cut(s); %s m left across %d dye lot(s) — about %d days at that rate.",
				FormatMetres(row.CutMM), windowDays, row.CutCount, FormatMetres(row.StockMM), row.Lots, row.CoverDays)
		} else {
			row.Note = fmt.Sprintf("No cut recorded against this design in the last %d days. That is not a rate of nought — it is no information about how fast it moves, and the cover cannot be worked out from it.", windowDays)
		}
		if row.UnknownBolt > 0 {
			row.Note += fmt.Sprintf(" %d bolt(s) of this design are not in the stock figure because their length is unknown.", row.UnknownBolt)
		}
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CutMM != out[j].CutMM {
			return out[i].CutMM > out[j].CutMM
		}
		return out[i].Design < out[j].Design
	})
	return out
}

// cutsInWindow is the lengths of this bolt's live cuts whose asserted event
// date falls in the window. It needs the register, so the ledger entries are
// carried on the state by Replay — see cutLog.
func (b *BoltState) cutsInWindow(from, to Date) []int64 {
	out := []int64{}
	for _, c := range b.cutLog {
		if c.On.Before(from) || c.On.After(to) {
			continue
		}
		out = append(out, c.MM)
	}
	return out
}

// ---------- drift ----------

// A DriftRow is one bolt's measuring record: what the book said, what the rule
// said, and how far apart they were.
type DriftRow struct {
	Code       string        `json:"code"`
	Design     string        `json:"design"`
	ShadeLot   string        `json:"shadeLot"`
	Events     []Measurement `json:"events"`
	TotalMM    int64         `json:"totalDriftMM"`
	Per100MCut int64         `json:"per100MCutMM"`
	Measured   bool          `json:"measured"`
	Note       string        `json:"note"`
}

// DriftReport is the per-bolt drift, plus the shop-wide picture.
//
// This is the report that pays for the tool. Recorded remaining and physically
// measured remaining always diverge: cloth stretches on the roll, the last
// 30 cm of every cut goes to the scissors, a busy counter rounds 2.4 m up to
// 2.5 m, and sometimes a cut never gets written up at all. The drift is the
// size of all of that put together, and a shop that knows its own figure can
// do something about it — price the shrinkage in, retrain whoever is
// measuring, or tighten up the recording. A tool that silently corrected the
// remaining length to match the rule would destroy that number every time it
// was generated.
type DriftReport struct {
	Rows []DriftRow `json:"rows"`
	// Measured bolts and metres: only bolts that have been measured twice can
	// show drift at all.
	BoltsWithDrift int      `json:"boltsWithDrift"`
	TotalDriftMM   int64    `json:"totalDriftMM"`
	CutBetweenMM   int64    `json:"cutBetweenMM"`
	Per100MCut     int64    `json:"per100MCutMM"`
	Known          bool     `json:"known"`
	Note           string   `json:"note"`
	NeverMeasured  []string `json:"neverMeasured"`
}

// Drift builds the drift report.
func (p *Replayed) Drift() DriftReport {
	out := DriftReport{Rows: []DriftRow{}, NeverMeasured: []string{}}
	for _, b := range p.List() {
		if !b.Verified {
			out.NeverMeasured = append(out.NeverMeasured, b.Code)
		}
		if len(b.Measurements) == 0 {
			continue
		}
		row := DriftRow{
			Code: b.Code, Design: b.Design, ShadeLot: b.ShadeLot,
			Events: b.Measurements, TotalMM: b.DriftTotalMM,
			Per100MCut: b.DriftPer100MCut, Measured: b.DriftMeasured,
		}
		for _, m := range b.Measurements {
			if !m.DriftKnown {
				continue
			}
			out.BoltsWithDrift++
			out.TotalDriftMM += m.DriftMM
			out.CutBetweenMM += m.CutSinceLastMM
			break
		}
		row.Note = driftNote(b)
		out.Rows = append(out.Rows, row)
	}
	sort.Slice(out.Rows, func(i, j int) bool { return abs64(out.Rows[i].TotalMM) > abs64(out.Rows[j].TotalMM) })
	if out.CutBetweenMM > 0 {
		numerator := out.TotalDriftMM * 100 * MMPerMetre
		if numerator >= 0 {
			out.Per100MCut = (numerator + out.CutBetweenMM/2) / out.CutBetweenMM
		} else {
			out.Per100MCut = -((-numerator + out.CutBetweenMM/2) / out.CutBetweenMM)
		}
		out.Known = true
		direction := "short of"
		if out.TotalDriftMM < 0 {
			direction = "over"
		}
		out.Note = fmt.Sprintf(
			"Across %d bolt(s) that have been measured a second time, the rolls came out %s m %s what the ledger said, over %s m cut between the measurements: about %s m per 100 m cut. Read it with the reasons beside each measurement — cutting loss and selvedge waste are a cost of doing business, a cut nobody recorded is not.",
			out.BoltsWithDrift, FormatMetres(abs64(out.TotalDriftMM)), direction,
			FormatMetres(out.CutBetweenMM), FormatMetres(abs64(out.Per100MCut)))
	} else {
		out.Note = "No bolt has been measured twice yet, so there is no drift figure. Drift is what this tool learns about your shop: measure a bolt that has had cloth cut off it since it was last measured, and the difference starts telling you about cutting loss and recording accuracy."
	}
	if len(out.NeverMeasured) > 0 {
		sort.Strings(out.NeverMeasured)
		out.Note += fmt.Sprintf(" %d bolt(s) have never been measured by this shop at all: %s.", len(out.NeverMeasured), strings.Join(out.NeverMeasured, ", "))
	}
	return out
}

func driftNote(b *BoltState) string {
	if !b.DriftMeasured {
		return fmt.Sprintf("Bolt %s has been measured, but there was no earlier length to compare it against, so this measurement establishes the length rather than revealing drift.", b.Code)
	}
	direction, size := "short of", b.DriftTotalMM
	if size < 0 {
		direction, size = "over", -size
	}
	return fmt.Sprintf("Bolt %s came out %s m %s the ledger, which is %s m per 100 m cut.",
		b.Code, FormatMetres(size), direction, FormatMetres(abs64(b.DriftPer100MCut)))
}

func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// ---------- the re-measure worklist ----------

// A MeasureTask is one bolt worth putting a rule on, and why.
type MeasureTask struct {
	Code     string `json:"code"`
	Design   string `json:"design"`
	ShadeLot string `json:"shadeLot"`
	Rack     string `json:"rack"`
	Why      string `json:"why"`
	// Priority: 0 unreconciled, 1 never measured, 2 drifted far, 3 stale.
	Priority int `json:"priority"`
}

// MeasureList is the bolts to measure, most useful first. It is the answer to
// "we have half an hour and a metre rule, which rolls do we pull down".
func (p *Replayed) MeasureList(settings Settings) []MeasureTask {
	out := []MeasureTask{}
	for _, b := range p.List() {
		task := MeasureTask{Code: b.Code, Design: b.Design, ShadeLot: b.ShadeLot, Rack: b.Rack}
		switch {
		case len(b.Faults) > 0:
			task.Priority = 0
			task.Why = "The ledger does not reconcile: a cut longer than the bolt had was recorded. Only a measurement can settle what is actually on it."
		case !b.RemainingKnown:
			task.Priority = 1
			task.Why = "No length has ever been recorded for this bolt. It is not full and it is not empty; it is unknown, and it is in none of the stock figures."
		case !b.Verified:
			task.Priority = 1
			task.Why = fmt.Sprintf("The only length this bolt has ever had is the supplier's ticket figure (%s m), less %s m cut since. Nobody here has checked it.", FormatMetres(b.StartMM), FormatMetres(b.CutTotalMM))
		case b.CutSinceVerifyMM >= settings.ReverifyAfterCutMM:
			task.Priority = 2
			task.Why = fmt.Sprintf("%s m has been cut from this bolt since it was last measured on %s, past your %s m re-measure threshold. This is where drift accumulates.", FormatMetres(b.CutSinceVerifyMM), b.VerifiedOn, FormatMetres(settings.ReverifyAfterCutMM))
		case b.DaysSinceVerify >= settings.ReverifyAfterDays:
			task.Priority = 3
			task.Why = fmt.Sprintf("Last measured %s, %d days ago, past your %d-day threshold.", b.VerifiedOn, b.DaysSinceVerify, settings.ReverifyAfterDays)
		default:
			continue
		}
		out = append(out, task)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority < out[j].Priority
		}
		return out[i].Code < out[j].Code
	})
	return out
}
