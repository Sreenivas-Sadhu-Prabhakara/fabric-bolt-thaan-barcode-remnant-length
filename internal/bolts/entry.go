package bolts

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// The register is a ledger of events, not a table of bolts.
//
// Nothing in this tool stores "how many metres are left on bolt TH-0042". That
// figure is DERIVED, every time it is asked for, by replaying the entries for
// that bolt in the order they were recorded. There is no stored running total
// to go stale, no field for a well-meaning edit to correct, and no way for the
// number on the screen to disagree with the entries behind it — because it is
// made out of them.
//
// What follows from that, and is enforced here:
//
//   - Entries are appended. There is no edit path and no delete path, in the
//     domain, in the API or in the interface.
//   - A mistake is fixed with a NEW entry that names the one it supersedes.
//     Both stay in the ledger. The superseded one is marked as superseded and
//     is still shown; the replay skips it.
//   - Entries replay in recording order (Seq), never in event-date order, so
//     an entry typed late cannot insert itself into the middle of a history
//     and change what every figure after it meant.
//   - The recording time and the asserted event date are separate fields of
//     separate types, both shown.

// Kind is what an entry says happened.
type Kind string

const (
	// KindReceive brings a bolt onto the register. It is the only entry that
	// creates a bolt, and it carries the bolt's attributes.
	KindReceive Kind = "receive"
	// KindCut takes cloth off a bolt: a sale, an issue to a tailor, a sample
	// piece, a damaged end cut away.
	KindCut Kind = "cut"
	// KindRemeasure records what a metre rule said when the bolt was actually
	// measured. It is an adjusting entry with a reason, not an overwrite.
	KindRemeasure Kind = "remeasure"
	// KindRelocate moves a bolt to another rack or godown position.
	KindRelocate Kind = "relocate"
)

// AllKinds is every entry kind, for the UI and for validation.
func AllKinds() []Kind { return []Kind{KindReceive, KindCut, KindRemeasure, KindRelocate} }

// Label is the kind in the words the counter uses.
func (k Kind) Label() string {
	switch k {
	case KindReceive:
		return "Bolt received"
	case KindCut:
		return "Cut"
	case KindRemeasure:
		return "Physically re-measured"
	case KindRelocate:
		return "Moved"
	}
	return string(k)
}

// LengthBasis records HOW a length figure was arrived at. It is not
// decoration: a length somebody measured and a length copied off the
// supplier's ticket are different kinds of fact, and a tool that prints them
// in the same column with the same authority is lying about what it knows.
type LengthBasis string

const (
	// BasisMeasured means somebody ran the cloth over a metre rule or a
	// measuring machine and this is what it said.
	BasisMeasured LengthBasis = "measured"
	// BasisSupplierLabel means the figure is off the ticket the mill or
	// wholesaler stuck on the bolt. It is usually close and routinely
	// generous.
	BasisSupplierLabel LengthBasis = "supplier-label"
	// BasisNotRecorded means NOBODY KNOWS. The bolt is on the rack and no
	// starting length was ever written down. This is not zero, it is not full,
	// and the tool must say so everywhere rather than compute a figure from
	// it.
	BasisNotRecorded LengthBasis = "not-recorded"
)

// AllBases is every basis, for the UI.
func AllBases() []LengthBasis {
	return []LengthBasis{BasisMeasured, BasisSupplierLabel, BasisNotRecorded}
}

// Label is the basis in plain words.
func (b LengthBasis) Label() string {
	switch b {
	case BasisMeasured:
		return "measured on a rule"
	case BasisSupplierLabel:
		return "supplier's ticket, not verified"
	case BasisNotRecorded:
		return "no starting length recorded"
	}
	return string(b)
}

// Verifies reports whether a figure on this basis counts as physically
// verified. Only a measurement does.
func (b LengthBasis) Verifies() bool { return b == BasisMeasured }

// BoltDetails are the attributes a receive entry gives a bolt. They are part
// of the entry, not a separate mutable record, so changing one means appending
// a receive entry that supersedes the original — and the original stays
// visible.
type BoltDetails struct {
	// Design is the design, quality or article code: what the cloth IS.
	Design string `json:"design"`
	// ShadeLot is the dye lot, batch or shade number off the selvedge or the
	// mill's ticket. See LotKey for why this is the most important field on
	// the bolt.
	ShadeLot string `json:"shadeLot"`
	// WidthMM is the cloth width in millimetres: 44 inches is 1118 mm.
	WidthMM int64 `json:"widthMM"`
	// Rack is where the bolt physically is.
	Rack string `json:"rack"`
	// RatePerMetreMinor is the cost or selling rate per metre in minor units
	// (paise, centavos), used for the stock value.
	RatePerMetreMinor int64 `json:"ratePerMetreMinor"`
	// Supplier and SupplierRef are where it came from and the mill's own bolt
	// or lot reference, kept so a shade complaint can be taken back to them.
	Supplier    string `json:"supplier,omitempty"`
	SupplierRef string `json:"supplierRef,omitempty"`
}

// UnmarkedLot is the shade lot to record when the bolt carries no lot marking
// at all. It is a real value with a real meaning, not a placeholder: see
// LotKey.
const UnmarkedLot = "UNMARKED"

// An Entry is one line of the ledger. Every field that can be absent is
// absent-able in a way that reads as absent, never as zero.
type Entry struct {
	// Seq is the position in the ledger, from 1, assigned by the register.
	// Replay order is Seq order.
	Seq int `json:"seq"`
	// Kind is what happened.
	Kind Kind `json:"kind"`
	// BoltCode is the bolt this entry is about: the thing on the barcode.
	BoltCode string `json:"boltCode"`

	// RecordedAt is this machine's clock at the moment of appending. Not
	// typed, not editable.
	RecordedAt time.Time `json:"recordedAt"`
	// EventDate is the day the person recording says the thing happened. It
	// is an assertion and is labelled as one.
	EventDate Date `json:"eventDate"`

	// Bolt is set on a receive entry only.
	Bolt *BoltDetails `json:"bolt,omitempty"`
	// LengthMM is the cut length on a cut, the starting length on a receive,
	// and the measured length on a re-measure. On a receive whose Basis is
	// BasisNotRecorded it means nothing and must not be read.
	LengthMM int64 `json:"lengthMM,omitempty"`
	// Basis is how LengthMM was arrived at, on receive and re-measure
	// entries.
	Basis LengthBasis `json:"basis,omitempty"`
	// Reason is required on a re-measure: why the roll was measured again and
	// what the person thinks explains the difference.
	Reason string `json:"reason,omitempty"`
	// Ref is a bill, challan or job number for a cut.
	Ref string `json:"ref,omitempty"`
	// Customer is who the cloth went to, for a cut.
	Customer string `json:"customer,omitempty"`
	// Rack is the new position on a relocate entry.
	Rack string `json:"rack,omitempty"`
	// By is the person at the counter.
	By string `json:"by,omitempty"`
	// Note is free text.
	Note string `json:"note,omitempty"`

	// Supersedes is the Seq of an earlier entry this one replaces. Zero means
	// it replaces nothing. This is the ONLY way to correct a mistake.
	Supersedes int `json:"supersedes,omitempty"`
}

// LotKey is the identity under which two bolts' cloth is interchangeable.
//
// THIS IS THE DOMAIN. Two bolts of the same design from different dye lots are
// not the same cloth. Put them in one garment and the shade step shows under a
// shop light and shows worse in daylight; the customer sees a fault, and they
// are right. So availability is never answered across lots as though it were
// one continuous piece, and the key that governs that is here.
//
// A bolt with no lot marking gets a key of its own — UNMARKED#<bolt code> —
// rather than joining one big UNMARKED pool. Pooling them would be the exact
// bug this field exists to prevent: an unmarked bolt is not known to match any
// other bolt, including the other unmarked ones, and treating "we do not know"
// as "they match" is how a shade step reaches a customer.
func LotKey(design, shadeLot, boltCode string) string {
	lot := strings.TrimSpace(shadeLot)
	if lot == "" || strings.EqualFold(lot, UnmarkedLot) {
		return design + " · " + UnmarkedLot + "#" + boltCode
	}
	return design + " · " + lot
}

// NormaliseCode puts a bolt code in its canonical form: trimmed, upper case,
// inner spaces collapsed out. The barcode and the typed code have to resolve
// to the same bolt or the label is worse than no label.
func NormaliseCode(code string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(code)) {
		if r == ' ' || r == '\t' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// ValidCodeChars is the set a bolt code may use, over and above A-Z and 0-9.
// Everything here is printable ASCII, so everything here goes in a Code 128
// Set B symbol.
const ValidCodeChars = "-/._"

// CheckCode validates a bolt code: something a scanner can carry, a human can
// read off a label, and a form can round-trip.
func CheckCode(code string) error {
	if code == "" {
		return errors.New("a bolt needs a code: it is what goes on the barcode and what the counter scans")
	}
	if len(code) > 24 {
		return fmt.Errorf("the bolt code %q is %d characters; keep it to 24 so the barcode fits a label", code, len(code))
	}
	for _, r := range code {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune(ValidCodeChars, r):
		default:
			return fmt.Errorf("the bolt code %q contains %q; use A-Z, 0-9 and %s only, so the code scans and prints the same everywhere", code, r, ValidCodeChars)
		}
	}
	return nil
}

// Validate checks an entry on its own terms — before the register checks it
// against the state of the bolt it is about.
//
// It is deliberately strict about the two things that silently corrupt a
// register: a length in the wrong unit, and a date that was never typed by
// anybody who knew what day it was.
func (e *Entry) Validate(now time.Time) error {
	e.BoltCode = NormaliseCode(e.BoltCode)
	if err := CheckCode(e.BoltCode); err != nil {
		return err
	}
	switch e.Kind {
	case KindReceive, KindCut, KindRemeasure, KindRelocate:
	default:
		return fmt.Errorf("%q is not an entry this register keeps", e.Kind)
	}

	e.Reason = strings.TrimSpace(e.Reason)
	e.Ref = strings.TrimSpace(e.Ref)
	e.Customer = strings.TrimSpace(e.Customer)
	e.Note = strings.TrimSpace(e.Note)
	e.By = strings.TrimSpace(e.By)
	e.Rack = strings.TrimSpace(e.Rack)

	// The event date. A date in the future is refused outright: nobody can
	// record a cut that has not been made. An event date earlier than today is
	// allowed, because a counter writes up the day's cuts in the evening — but
	// it does not move the entry in the ledger, and the register marks how
	// many days after the asserted event the entry was actually recorded.
	today := Today(now)
	if e.EventDate.IsZero() {
		e.EventDate = today
	}
	if e.EventDate.After(today) {
		return fmt.Errorf("the event date %s is in the future; this register records what has happened, not what is going to", e.EventDate)
	}
	if today.DaysUntil(e.EventDate) < -MaxBackDays {
		return fmt.Errorf("the event date %s is more than %d days before today; if the ledger is being written up from old bill books, say so in the note and record it as of the day you are entering it", e.EventDate, MaxBackDays)
	}

	switch e.Kind {
	case KindReceive:
		if e.Bolt == nil {
			return errors.New("a receive entry has to carry the bolt's details")
		}
		e.Bolt.Design = strings.TrimSpace(e.Bolt.Design)
		e.Bolt.ShadeLot = strings.TrimSpace(e.Bolt.ShadeLot)
		e.Bolt.Rack = strings.TrimSpace(e.Bolt.Rack)
		e.Bolt.Supplier = strings.TrimSpace(e.Bolt.Supplier)
		e.Bolt.SupplierRef = strings.TrimSpace(e.Bolt.SupplierRef)
		if e.Bolt.Design == "" {
			return errors.New("the design or quality code is needed: it is half of what makes two bolts the same cloth")
		}
		if e.Bolt.ShadeLot == "" {
			return fmt.Errorf("the shade or dye lot is needed: it is the other half. If the bolt carries no lot marking, record it as %s — this tool then treats that bolt as matching no other bolt, which is the truth", UnmarkedLot)
		}
		if e.Bolt.WidthMM <= 0 || e.Bolt.WidthMM > MaxWidthMM {
			return fmt.Errorf("the cloth width %d mm is not a width; 44 inches is 1118 mm", e.Bolt.WidthMM)
		}
		if e.Bolt.RatePerMetreMinor < 0 {
			return errors.New("a rate per metre cannot be negative")
		}
		switch e.Basis {
		case BasisMeasured, BasisSupplierLabel:
			if e.LengthMM <= 0 {
				return errors.New("a starting length of nought is not a length; either record the metres or set the basis to \"no starting length recorded\"")
			}
			if e.LengthMM > MaxLengthMM {
				return fmt.Errorf("a starting length of %s m is past a kilometre; check the unit", FormatMetres(e.LengthMM))
			}
		case BasisNotRecorded:
			// Allowed, and the whole register is built to handle it: a bolt
			// nobody measured. LengthMM is meaningless here and is zeroed so
			// nothing downstream can read it as a figure.
			e.LengthMM = 0
		default:
			return fmt.Errorf("%q is not a basis for a starting length; it is measured, supplier-label or not-recorded", e.Basis)
		}

	case KindCut:
		if e.LengthMM <= 0 {
			return errors.New("a cut has to have a length: how many metres came off the bolt")
		}
		if e.LengthMM > MaxLengthMM {
			return fmt.Errorf("a cut of %s m is past a kilometre; check the unit", FormatMetres(e.LengthMM))
		}
		e.Basis = ""
		e.Bolt = nil

	case KindRemeasure:
		if e.Reason == "" {
			return errors.New("a re-measure needs a reason: what made you measure it, and what you think explains the difference. The drift between the recorded length and the measured one is the most useful number this tool produces, and it is worthless without the reason beside it")
		}
		if e.LengthMM < 0 || e.LengthMM > MaxLengthMM {
			return fmt.Errorf("%s m is not a measured length", FormatMetres(e.LengthMM))
		}
		e.Basis = BasisMeasured
		e.Bolt = nil

	case KindRelocate:
		if e.Rack == "" {
			return errors.New("a move needs somewhere to move to")
		}
		e.LengthMM = 0
		e.Basis = ""
		e.Bolt = nil
	}
	return nil
}

// MaxBackDays is how far back an asserted event date may reach. A shop writing
// up yesterday's cuts is ordinary; a shop entering a cut from four months ago
// is reconstructing, and should say so in the note rather than have the tool
// present it as a contemporaneous record.
const MaxBackDays = 60
