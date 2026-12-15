package bolts

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Shop is who is keeping the register. It is printed on labels and exports and
// is used for nothing else.
type Shop struct {
	Name     string `json:"name"`
	Place    string `json:"place"`
	Currency string `json:"currency"`
}

// Settings are the operator's own thresholds. None of them is a statutory
// figure — there is no statute in this tool — so each is simply a number the
// shop picks, with the tool's default stated beside it.
type Settings struct {
	// RemnantThresholdMM is the length at or below which a piece stops being
	// stock and starts being a remnant to clear. A metre is the default
	// because under a metre serves almost no garment.
	RemnantThresholdMM int64 `json:"remnantThresholdMM"`
	// MovementWindowDays is the window the fast-mover figures are taken over.
	MovementWindowDays int `json:"movementWindowDays"`
	// ReverifyAfterDays is how long a measured figure is treated as fresh
	// before the tool starts asking for a re-measure. Cloth does not change on
	// the rack, but the record of it drifts with every cut, so a bolt that has
	// been cut many times since it was last measured is the one worth
	// re-measuring.
	ReverifyAfterDays int `json:"reverifyAfterDays"`
	// ReverifyAfterCutMM is the same test by metres cut rather than days.
	ReverifyAfterCutMM int64 `json:"reverifyAfterCutMM"`
}

// DefaultSettings are the tool's starting numbers. Every one of them is a
// judgement, not a rule, and the UI says so.
func DefaultSettings() Settings {
	return Settings{
		RemnantThresholdMM: 1_000,
		MovementWindowDays: 30,
		ReverifyAfterDays:  90,
		ReverifyAfterCutMM: 50_000,
	}
}

// A Register is the whole of the stored state: who the shop is, their
// thresholds, and the ledger.
//
// Note what is NOT in here: there is no Bolts field. A bolt is not a row that
// gets updated; it is what the entries about a bolt code add up to.
type Register struct {
	Shop     Shop     `json:"shop"`
	Settings Settings `json:"settings"`
	Entries  []Entry  `json:"entries"`
	NextSeq  int      `json:"nextSeq"`
}

// New is an empty register with the default settings.
func New() *Register {
	return &Register{
		Shop:     Shop{Currency: "INR"},
		Settings: DefaultSettings(),
		Entries:  []Entry{},
		NextSeq:  1,
	}
}

// Normalise repairs what a hand-edited or older data file might be missing,
// without inventing anything: it does not renumber entries, drop them or
// reorder them, because every one of those would change what the register says
// happened.
func (r *Register) Normalise() {
	if r.Entries == nil {
		r.Entries = []Entry{}
	}
	if r.Settings.RemnantThresholdMM <= 0 {
		r.Settings.RemnantThresholdMM = DefaultSettings().RemnantThresholdMM
	}
	if r.Settings.MovementWindowDays <= 0 {
		r.Settings.MovementWindowDays = DefaultSettings().MovementWindowDays
	}
	if r.Settings.ReverifyAfterDays <= 0 {
		r.Settings.ReverifyAfterDays = DefaultSettings().ReverifyAfterDays
	}
	if r.Settings.ReverifyAfterCutMM <= 0 {
		r.Settings.ReverifyAfterCutMM = DefaultSettings().ReverifyAfterCutMM
	}
	if r.Shop.Currency == "" {
		r.Shop.Currency = "INR"
	}
	sort.SliceStable(r.Entries, func(i, j int) bool { return r.Entries[i].Seq < r.Entries[j].Seq })
	highest := 0
	for i := range r.Entries {
		r.Entries[i].BoltCode = NormaliseCode(r.Entries[i].BoltCode)
		if r.Entries[i].Seq > highest {
			highest = r.Entries[i].Seq
		}
	}
	if r.NextSeq <= highest {
		r.NextSeq = highest + 1
	}
}

// CurrencySymbol is what to print in front of an amount.
func (r *Register) CurrencySymbol() string {
	switch strings.ToUpper(r.Shop.Currency) {
	case "PHP":
		return "₱"
	default:
		return "₹"
	}
}

// ---------- faults ----------

// FaultKind names a reconciliation failure.
type FaultKind string

const (
	// FaultOverCut is a cut longer than the bolt had left. It is not a state
	// this register will hold: cloth that is not on the roll cannot come off
	// it. Either a cut went unrecorded, or a length was measured or typed
	// wrongly, and the fix is a re-measure or a correction — not a negative
	// remaining length and not a quiet clamp to nought.
	FaultOverCut FaultKind = "cut-exceeds-remaining"
	// FaultOrphan is an entry about a bolt that was never received. The
	// register refuses to append one, so finding one means the data file was
	// edited outside this tool.
	FaultOrphan FaultKind = "entry-for-unknown-bolt"
	// FaultBadSupersede is a supersede pointing at an entry that is not there,
	// belongs to another bolt, or has already been superseded.
	FaultBadSupersede FaultKind = "supersede-does-not-resolve"
	// FaultDuplicateBolt is a second receive entry creating a bolt code that
	// already exists without superseding the first.
	FaultDuplicateBolt FaultKind = "bolt-received-twice"
)

// A Fault is a reconciliation failure found while replaying. It names the
// bolt, the entry and the size of the discrepancy, because "stock mismatch" is
// not an actionable sentence and "bolt TH-0042: a cut of 8.000 m was recorded
// against 5.400 m remaining, 2.600 m more than the roll had" is.
type Fault struct {
	Kind        FaultKind `json:"kind"`
	Seq         int       `json:"seq"`
	BoltCode    string    `json:"boltCode"`
	Message     string    `json:"message"`
	RequestedMM int64     `json:"requestedMM,omitempty"`
	RemainingMM int64     `json:"remainingMM,omitempty"`
	ShortfallMM int64     `json:"shortfallMM,omitempty"`
}

// Error lets a Fault be returned as an error from Append, so the counter sees
// the same sentence the reconciliation report would show.
func (f Fault) Error() string { return f.Message }

// ---------- derived state ----------

// A Measurement is one physical re-measure and what it revealed.
//
// The drift — what the ledger said the bolt had, less what the rule said it
// had — is the single most useful number this tool produces. It is cutting
// loss, selvedge waste, stretch, over-generous measuring at the counter and
// cuts that never got recorded, all together. Hiding it inside a silent
// correction, which is what an "edit the remaining length" box would do,
// throws away the only measurement of the shop's own accuracy that anybody
// will ever take.
type Measurement struct {
	Seq        int    `json:"seq"`
	On         Date   `json:"on"`
	MeasuredMM int64  `json:"measuredMM"`
	Reason     string `json:"reason"`
	By         string `json:"by,omitempty"`

	// RecordedBeforeMM is what the replay said the bolt had just before the
	// rule was put on it. DriftKnown is false when the bolt had no known
	// length at all — the first measurement of a never-measured bolt
	// establishes a length and reveals no drift, and reporting nought drift
	// there would be a fabrication.
	RecordedBeforeMM int64 `json:"recordedBeforeMM"`
	DriftKnown       bool  `json:"driftKnown"`
	// DriftMM is RecordedBeforeMM − MeasuredMM. Positive means the roll has
	// LESS than the book said.
	DriftMM int64 `json:"driftMM"`
	// CutSinceLastMM is how many metres were cut between this measurement and
	// the previous one, which is what the drift should be judged against: 0.4
	// m lost over 60 m cut is ordinary, over 2 m cut it is not.
	CutSinceLastMM int64 `json:"cutSinceLastMM"`
}

// A Derivation says where a figure came from. Trap 10 in this catalogue's
// brief, and the reason the interface can show a number without the operator
// having to trust it: the sentence names the entries it was built from.
type Derivation struct {
	Known    bool   `json:"known"`
	Verified bool   `json:"verified"`
	From     []int  `json:"from"`
	Sentence string `json:"sentence"`
}

// A BoltState is one bolt as the ledger leaves it. Nothing here is stored;
// every field is produced by Replay.
type BoltState struct {
	Code   string `json:"code"`
	LotKey string `json:"lotKey"`
	BoltDetails

	ReceivedOn   Date  `json:"receivedOn"`
	ReceiveSeq   int   `json:"receiveSeq"`
	SupersededBy int   `json:"receiveSupersededBy,omitempty"`
	EntryCount   int   `json:"entryCount"`
	CutCount     int   `json:"cutCount"`
	CutTotalMM   int64 `json:"cutTotalMM"`
	LastActivity Date  `json:"lastActivity"`
	LastCutOn    Date  `json:"lastCutOn"`

	// StartKnown is false for a bolt that arrived with no length recorded.
	// StartMM must not be read when it is false.
	StartKnown bool        `json:"startKnown"`
	StartMM    int64       `json:"startMM"`
	StartBasis LengthBasis `json:"startBasis"`

	// RemainingKnown is the flag that keeps this tool honest. A bolt with no
	// starting length has no remaining length — not nought, not full — and
	// every report has to carry that distinction rather than print a figure.
	RemainingKnown bool  `json:"remainingKnown"`
	RemainingMM    int64 `json:"remainingMM"`

	// Verified is whether this bolt's length has EVER been physically
	// measured, by this shop, since it arrived: either measured at receipt or
	// re-measured later. A bolt whose only length is off the supplier's ticket
	// is NOT verified, and "no cuts recorded" never makes a bolt verified.
	Verified         bool  `json:"verified"`
	VerifiedOn       Date  `json:"verifiedOn"`
	VerifiedSeq      int   `json:"verifiedSeq"`
	CutSinceVerifyMM int64 `json:"cutSinceVerifyMM"`
	DaysSinceVerify  int   `json:"daysSinceVerify"`

	Measurements []Measurement `json:"measurements"`
	// DriftTotalMM is the sum of every known drift on this bolt.
	DriftTotalMM int64 `json:"driftTotalMM"`
	// DriftPer100MCut is the drift expressed against the cloth cut between
	// measurements, in millimetres per 100 metres cut, so bolts of different
	// sizes can be compared. Zero with DriftMeasured false means there is not
	// enough to say.
	DriftPer100MCut int64 `json:"driftPer100MCut"`
	DriftMeasured   bool  `json:"driftMeasured"`

	Remnant bool    `json:"remnant"`
	Faults  []Fault `json:"faults,omitempty"`

	// Remaining is the derivation of RemainingMM: the entries behind it, in
	// one sentence.
	Remaining Derivation `json:"remaining"`

	// cutLog is every live cut against this bolt with the date it was
	// asserted for, kept for the movement report. It is unexported because it
	// is a replay detail, not state: the ledger already holds it.
	cutLog []cutRecord
}

// A cutRecord is one cut as the movement report needs it.
type cutRecord struct {
	Seq int
	On  Date
	MM  int64
}

// Interchangeable reports whether cloth from this bolt and cloth from another
// may go in the same garment: the same design and the same dye lot.
func (b *BoltState) Interchangeable(other *BoltState) bool {
	return b.LotKey == other.LotKey
}

// NeedsReverify reports whether the bolt is far enough from its last
// measurement to be worth putting a rule on, by either test in Settings.
func (b *BoltState) NeedsReverify(s Settings) bool {
	if !b.Verified {
		return true
	}
	if b.CutSinceVerifyMM >= s.ReverifyAfterCutMM {
		return true
	}
	return b.DaysSinceVerify >= s.ReverifyAfterDays
}

// A Replayed register is every bolt plus every fault found getting there.
type Replayed struct {
	Bolts      map[string]*BoltState `json:"bolts"`
	Order      []string              `json:"order"`
	Faults     []Fault               `json:"faults"`
	Superseded map[int]int           `json:"superseded"`
	AsOf       Date                  `json:"asOf"`
}

// Bolt is one bolt's state, or nil.
func (p *Replayed) Bolt(code string) *BoltState { return p.Bolts[NormaliseCode(code)] }

// List is every bolt in receive order.
func (p *Replayed) List() []*BoltState {
	out := make([]*BoltState, 0, len(p.Order))
	for _, code := range p.Order {
		out = append(out, p.Bolts[code])
	}
	return out
}

// Replay derives every bolt's state from the ledger.
//
// The algorithm, in full, because everything this tool says rests on it:
//
//  1. Work out which entries are superseded. A superseding entry is itself
//     live unless something supersedes it in turn.
//  2. Walk the live entries in Seq order — recording order, never event-date
//     order.
//  3. A receive creates the bolt and sets the baseline length and its basis.
//  4. A cut subtracts, if the bolt has a known length. If the cut is longer
//     than what is left, that is a reconciliation FAULT: the remaining length
//     is left as it was, the fault is recorded against the bolt and the
//     register, and no figure is clamped or allowed to go negative.
//  5. A re-measure records the drift against what the ledger said, then
//     becomes the new baseline. It is the only thing that makes a bolt
//     verified after receipt.
//  6. A relocate moves it.
//
// A cut against a bolt with no known length is accepted and counted — the
// cloth did come off the roll — but it cannot produce a remaining length,
// because there was never a figure to subtract from. The bolt stays "length
// not known", which is the truth, and the re-measure prompt is where it shows
// up.
func (r *Register) Replay(asOf Date) *Replayed {
	out := &Replayed{
		Bolts:      map[string]*BoltState{},
		Order:      []string{},
		Faults:     []Fault{},
		Superseded: map[int]int{},
		AsOf:       asOf,
	}
	bySeq := map[int]*Entry{}
	for i := range r.Entries {
		bySeq[r.Entries[i].Seq] = &r.Entries[i]
	}
	for i := range r.Entries {
		e := &r.Entries[i]
		if e.Supersedes == 0 {
			continue
		}
		target, ok := bySeq[e.Supersedes]
		if !ok {
			out.Faults = append(out.Faults, Fault{
				Kind: FaultBadSupersede, Seq: e.Seq, BoltCode: e.BoltCode,
				Message: fmt.Sprintf("entry %d says it replaces entry %d, and there is no entry %d in this register", e.Seq, e.Supersedes, e.Supersedes),
			})
			continue
		}
		if target.BoltCode != e.BoltCode {
			out.Faults = append(out.Faults, Fault{
				Kind: FaultBadSupersede, Seq: e.Seq, BoltCode: e.BoltCode,
				Message: fmt.Sprintf("entry %d is about bolt %s but replaces entry %d, which is about bolt %s", e.Seq, e.BoltCode, target.Seq, target.BoltCode),
			})
			continue
		}
		if prior, already := out.Superseded[e.Supersedes]; already {
			out.Faults = append(out.Faults, Fault{
				Kind: FaultBadSupersede, Seq: e.Seq, BoltCode: e.BoltCode,
				Message: fmt.Sprintf("entry %d was already replaced by entry %d; entry %d cannot replace it as well", e.Supersedes, prior, e.Seq),
			})
			continue
		}
		out.Superseded[e.Supersedes] = e.Seq
	}

	// cutSinceMeasure tracks, per bolt, the cloth cut since the last
	// measurement point, which is what a drift figure has to be read against.
	cutSinceMeasure := map[string]int64{}
	driftedCut := map[string]int64{}

	for i := range r.Entries {
		e := &r.Entries[i]
		if _, dead := out.Superseded[e.Seq]; dead {
			continue
		}
		code := e.BoltCode
		bolt := out.Bolts[code]

		if e.Kind == KindReceive {
			if bolt != nil {
				out.Faults = append(out.Faults, Fault{
					Kind: FaultDuplicateBolt, Seq: e.Seq, BoltCode: code,
					Message: fmt.Sprintf("bolt %s is received twice, by entries %d and %d, and the second does not replace the first — two different rolls are sharing one barcode", code, bolt.ReceiveSeq, e.Seq),
				})
				continue
			}
			bolt = &BoltState{
				Code:         code,
				BoltDetails:  *e.Bolt,
				ReceivedOn:   e.EventDate,
				ReceiveSeq:   e.Seq,
				LastActivity: e.EventDate,
				StartBasis:   e.Basis,
				Measurements: []Measurement{},
			}
			bolt.LotKey = LotKey(bolt.Design, bolt.ShadeLot, code)
			if e.Basis != BasisNotRecorded {
				bolt.StartKnown = true
				bolt.StartMM = e.LengthMM
				bolt.RemainingKnown = true
				bolt.RemainingMM = e.LengthMM
			}
			if e.Basis.Verifies() {
				bolt.Verified = true
				bolt.VerifiedOn = e.EventDate
				bolt.VerifiedSeq = e.Seq
			}
			bolt.EntryCount = 1
			bolt.Remaining = Derivation{From: []int{e.Seq}}
			out.Bolts[code] = bolt
			out.Order = append(out.Order, code)
			continue
		}

		if bolt == nil {
			out.Faults = append(out.Faults, Fault{
				Kind: FaultOrphan, Seq: e.Seq, BoltCode: code,
				Message: fmt.Sprintf("entry %d is a %s against bolt %s, and no bolt %s was ever received onto this register", e.Seq, e.Kind, code, code),
			})
			continue
		}
		bolt.EntryCount++
		if e.EventDate.After(bolt.LastActivity) {
			bolt.LastActivity = e.EventDate
		}

		switch e.Kind {
		case KindCut:
			bolt.CutCount++
			bolt.CutTotalMM += e.LengthMM
			bolt.cutLog = append(bolt.cutLog, cutRecord{Seq: e.Seq, On: e.EventDate, MM: e.LengthMM})
			bolt.CutSinceVerifyMM += e.LengthMM
			cutSinceMeasure[code] += e.LengthMM
			if e.EventDate.After(bolt.LastCutOn) {
				bolt.LastCutOn = e.EventDate
			}
			if !bolt.RemainingKnown {
				// Nothing to subtract from, and nothing to invent.
				bolt.Remaining.From = append(bolt.Remaining.From, e.Seq)
				continue
			}
			if e.LengthMM > bolt.RemainingMM {
				fault := Fault{
					Kind: FaultOverCut, Seq: e.Seq, BoltCode: code,
					RequestedMM: e.LengthMM, RemainingMM: bolt.RemainingMM,
					ShortfallMM: e.LengthMM - bolt.RemainingMM,
					Message: fmt.Sprintf(
						"bolt %s (%s, shade lot %s): entry %d records a cut of %s m against %s m remaining — %s m more than the roll had. A cut longer than the bolt is not possible, so either a cut went unrecorded or a length was measured wrongly. Measure the bolt and record a re-measure, or correct the entry that is wrong; this register will not hold a negative length and has not reduced this bolt to nought.",
						code, bolt.Design, bolt.ShadeLot, e.Seq,
						FormatMetres(e.LengthMM), FormatMetres(bolt.RemainingMM),
						FormatMetres(e.LengthMM-bolt.RemainingMM)),
				}
				bolt.Faults = append(bolt.Faults, fault)
				out.Faults = append(out.Faults, fault)
				bolt.Remaining.From = append(bolt.Remaining.From, e.Seq)
				continue
			}
			bolt.RemainingMM -= e.LengthMM
			bolt.Remaining.From = append(bolt.Remaining.From, e.Seq)

		case KindRemeasure:
			m := Measurement{
				Seq: e.Seq, On: e.EventDate, MeasuredMM: e.LengthMM,
				Reason: e.Reason, By: e.By,
				CutSinceLastMM: cutSinceMeasure[code],
			}
			if bolt.RemainingKnown {
				m.RecordedBeforeMM = bolt.RemainingMM
				m.DriftKnown = true
				m.DriftMM = bolt.RemainingMM - e.LengthMM
				bolt.DriftTotalMM += m.DriftMM
				driftedCut[code] += cutSinceMeasure[code]
			}
			bolt.Measurements = append(bolt.Measurements, m)
			bolt.RemainingKnown = true
			bolt.RemainingMM = e.LengthMM
			bolt.Verified = true
			bolt.VerifiedOn = e.EventDate
			bolt.VerifiedSeq = e.Seq
			bolt.CutSinceVerifyMM = 0
			cutSinceMeasure[code] = 0
			// A measurement restarts the derivation: everything before it is
			// now behind a physical fact.
			bolt.Remaining.From = []int{e.Seq}

		case KindRelocate:
			bolt.Rack = e.Rack
		}
	}

	for _, code := range out.Order {
		r.finish(out.Bolts[code], driftedCut[code], asOf)
	}
	sort.SliceStable(out.Faults, func(i, j int) bool { return out.Faults[i].Seq < out.Faults[j].Seq })
	return out
}

// finish fills in the figures that can only be worked out once the whole
// ledger has been walked: the derivation sentence, the drift rate, the remnant
// flag and the days since the bolt was last measured.
func (r *Register) finish(b *BoltState, driftedCutMM int64, asOf Date) {
	if b.Verified && !b.VerifiedOn.IsZero() {
		b.DaysSinceVerify = b.VerifiedOn.DaysUntil(asOf)
	}
	if driftedCutMM > 0 {
		// Drift per 100 metres cut, in millimetres, rounded half up. Integer
		// arithmetic throughout; the sign is kept.
		numerator := b.DriftTotalMM * 100 * MMPerMetre
		if numerator >= 0 {
			b.DriftPer100MCut = (numerator + driftedCutMM/2) / driftedCutMM
		} else {
			b.DriftPer100MCut = -((-numerator + driftedCutMM/2) / driftedCutMM)
		}
		b.DriftMeasured = true
	}
	b.Remnant = b.RemainingKnown && b.RemainingMM > 0 && b.RemainingMM <= r.Settings.RemnantThresholdMM
	b.Remaining.Known = b.RemainingKnown
	b.Remaining.Verified = b.Verified
	b.Remaining.Sentence = b.remainingSentence()
}

// remainingSentence writes, in one line, exactly how the remaining length was
// arrived at and how much weight to put on it.
func (b *BoltState) remainingSentence() string {
	if len(b.Faults) > 0 {
		return fmt.Sprintf(
			"NOT RECONCILED. The last figure this ledger could stand behind is %s m, but entry %d records a cut longer than the bolt had. Treat this bolt as unknown until it has been measured.",
			FormatMetres(b.RemainingMM), b.Faults[0].Seq)
	}
	if !b.RemainingKnown {
		if b.CutCount > 0 {
			return fmt.Sprintf(
				"NOT KNOWN. Bolt %s was taken onto the register with no starting length (%s), and %d cut(s) totalling %s m have come off it since. A remaining length cannot be derived from that — it can only be measured. This bolt is not full and it is not empty; nobody has measured it.",
				b.Code, b.StartBasis.Label(), b.CutCount, FormatMetres(b.CutTotalMM))
		}
		return fmt.Sprintf(
			"NOT KNOWN. Bolt %s was taken onto the register with no starting length (%s) and has never been measured. No cuts recorded does NOT mean the bolt is full — it means nobody has put a rule on it.",
			b.Code, b.StartBasis.Label())
	}

	baseSeq, baseWord, baseMM, verified := b.ReceiveSeq, "starting length", b.StartMM, b.StartBasis.Verifies()
	cutsAfter, cutMM := b.CutCount, b.CutTotalMM
	if n := len(b.Measurements); n > 0 {
		last := b.Measurements[n-1]
		baseSeq, baseWord, baseMM, verified = last.Seq, "measured length", last.MeasuredMM, true
		cutsAfter, cutMM = 0, 0
		for _, seq := range b.Remaining.From {
			if seq != last.Seq {
				cutsAfter++
			}
		}
		cutMM = baseMM - b.RemainingMM
	}

	qualifier := "not verified by this shop — it is the supplier's figure"
	if verified {
		qualifier = "measured"
	}
	if b.StartBasis == BasisSupplierLabel && len(b.Measurements) == 0 && b.CutCount == 0 {
		qualifier += ", and no cut has been recorded against it, which is not the same as the bolt being untouched"
	}
	if cutsAfter == 0 {
		return fmt.Sprintf("%s m: the %s of %s m from entry %d (%s), with nothing cut from it since.",
			FormatMetres(b.RemainingMM), baseWord, FormatMetres(baseMM), baseSeq, qualifier)
	}
	return fmt.Sprintf("%s m: the %s of %s m from entry %d (%s), less %d cut(s) totalling %s m.",
		FormatMetres(b.RemainingMM), baseWord, FormatMetres(baseMM), baseSeq, qualifier,
		cutsAfter, FormatMetres(cutMM))
}

// ---------- appending ----------

// Append validates an entry, checks it against the bolt it is about, and adds
// it to the ledger. It is the only way anything enters the register.
//
// The check against the bolt is done by replaying the whole ledger with the
// new entry on the end and looking at what comes out. That is slower than
// keeping a running total — and it is the point: the rule that a cut cannot
// exceed what is left is enforced by the same code that reports it, so the two
// can never disagree. It also catches the subtle case, which a running total
// would not: a correction that REPLACES an old cut with a longer one, making a
// cut three entries later impossible retrospectively.
func (r *Register) Append(e Entry, now time.Time) (Entry, error) {
	if err := e.Validate(now); err != nil {
		return Entry{}, err
	}
	e.Seq = r.NextSeq
	e.RecordedAt = now

	asOf := Today(now)
	before := r.Replay(asOf)
	existing := before.Bolt(e.BoltCode)

	switch e.Kind {
	case KindReceive:
		if existing != nil && e.Supersedes == 0 {
			return Entry{}, fmt.Errorf(
				"bolt %s is already on the register — received %s, design %s, shade lot %s. Two rolls cannot share a barcode: give this one its own code, or supersede the earlier entry if you are correcting it",
				e.BoltCode, existing.ReceivedOn, existing.Design, existing.ShadeLot)
		}
	default:
		if existing == nil {
			return Entry{}, fmt.Errorf(
				"there is no bolt %s on this register. A scan that finds nothing is not an empty bolt — it is an unknown one: either the label belongs to a bolt nobody has booked in, or the code was mistyped. Book the bolt in with a receive entry first",
				e.BoltCode)
		}
	}
	if e.Supersedes != 0 {
		if err := r.checkSupersede(e, before); err != nil {
			return Entry{}, err
		}
	}

	// Replay with the candidate appended and refuse it if the bolt it touches
	// comes out unreconciled.
	trial := &Register{Shop: r.Shop, Settings: r.Settings, NextSeq: r.NextSeq + 1}
	trial.Entries = append(append(make([]Entry, 0, len(r.Entries)+1), r.Entries...), e)
	after := trial.Replay(asOf)
	if bolt := after.Bolt(e.BoltCode); bolt != nil && len(bolt.Faults) > 0 {
		wasFaulty := existing != nil && len(existing.Faults) > 0
		if !wasFaulty {
			return Entry{}, bolt.Faults[0]
		}
	}

	r.Entries = append(r.Entries, e)
	r.NextSeq++
	return e, nil
}

// checkSupersede refuses a correction that does not hang together: a target
// that is not there, belongs to another bolt, is already replaced, or is a
// different kind of entry from the one replacing it.
func (r *Register) checkSupersede(e Entry, before *Replayed) error {
	var target *Entry
	for i := range r.Entries {
		if r.Entries[i].Seq == e.Supersedes {
			target = &r.Entries[i]
			break
		}
	}
	if target == nil {
		return fmt.Errorf("there is no entry %d to correct", e.Supersedes)
	}
	if target.BoltCode != e.BoltCode {
		return fmt.Errorf("entry %d is about bolt %s, and this correction is about bolt %s. A correction replaces one entry about one bolt", target.Seq, target.BoltCode, e.BoltCode)
	}
	if target.Kind != e.Kind {
		return fmt.Errorf("entry %d is a %s and this correction is a %s. A correction replaces an entry with the same kind of entry; if the wrong kind was recorded, correct it to a harmless version and add the right one", target.Seq, target.Kind, e.Kind)
	}
	if by, already := before.Superseded[e.Supersedes]; already {
		return fmt.Errorf("entry %d has already been corrected by entry %d. Correct entry %d instead — corrections chain forward, they do not fork", e.Supersedes, by, by)
	}
	return nil
}

// Supersedes reports which entry, if any, replaces the given one. The UI shows
// a superseded entry struck through with a pointer to its replacement, rather
// than removing it, because a register you can take things out of is not a
// register.
func (p *Replayed) SupersededBy(seq int) (int, bool) {
	by, ok := p.Superseded[seq]
	return by, ok
}

// EntriesFor is every entry about one bolt, in ledger order, superseded ones
// included and flagged.
type LedgerLine struct {
	Entry
	Dead         bool   `json:"dead"`
	SupersededBy int    `json:"supersededBy,omitempty"`
	RecordedDays int    `json:"recordedDays"`
	KindLabel    string `json:"kindLabel"`
}

// Ledger is the whole ledger as display lines, newest first when newestFirst
// is set. RecordedDays is how many days after the asserted event date the
// entry was actually recorded — nought for same-day, which is what most should
// be.
func (r *Register) Ledger(p *Replayed, boltCode string, newestFirst bool) []LedgerLine {
	want := NormaliseCode(boltCode)
	out := []LedgerLine{}
	for i := range r.Entries {
		e := r.Entries[i]
		if want != "" && e.BoltCode != want {
			continue
		}
		line := LedgerLine{Entry: e, KindLabel: e.Kind.Label()}
		if by, dead := p.Superseded[e.Seq]; dead {
			line.Dead, line.SupersededBy = true, by
		}
		if !e.EventDate.IsZero() && !e.RecordedAt.IsZero() {
			line.RecordedDays = e.EventDate.DaysUntil(DateOf(e.RecordedAt))
		}
		out = append(out, line)
	}
	if newestFirst {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out
}
