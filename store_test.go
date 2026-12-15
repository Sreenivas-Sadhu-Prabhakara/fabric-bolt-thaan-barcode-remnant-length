package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/fabric-bolt-thaan-barcode-remnant-length/internal/bolts"
)

func TestStoreRoundTripsTheLedger(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("opening the tool must not create a file until something is saved")
	}

	err = store.Write(func(reg *bolts.Register) error {
		reg.Shop = bolts.Shop{Name: "Test", Currency: "INR"}
		_, err := reg.Append(bolts.Entry{
			Kind: bolts.KindReceive, BoltCode: "TH-0001", Basis: bolts.BasisMeasured, LengthMM: 30_000,
			Bolt: &bolts.BoltDetails{Design: "COTTON", ShadeLot: "L-1", WidthMM: 1118, RatePerMetreMinor: 18_000},
		}, fixedNow)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened.Read(func(reg *bolts.Register) {
		if len(reg.Entries) != 1 || reg.NextSeq != 2 {
			t.Fatalf("the ledger did not survive the round trip: %d entries, next %d", len(reg.Entries), reg.NextSeq)
		}
		b := reg.Replay(bolts.Today(fixedNow)).Bolt("TH-0001")
		if b == nil || b.RemainingMM != 30_000 {
			t.Fatalf("the bolt did not come back: %+v", b)
		}
	})

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("the data file is the shop's own record and should not be world-readable: %v", info.Mode().Perm())
	}
	// No temporary files left behind.
	entries, _ := os.ReadDir(filepath.Dir(path))
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".tmp-") {
			t.Errorf("a temporary file was left behind: %s", entry.Name())
		}
	}
}

func TestStoreRefusesToStartOverOnAFileItCannotParse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := OpenStore(path)
	if err == nil {
		t.Fatal("a register that will not parse must stop the tool, not be silently replaced with an empty one")
	}
	if !strings.Contains(err.Error(), "NOT been touched") {
		t.Errorf("the error must reassure the owner the file is intact: %q", err)
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != "{not json" {
		t.Error("the unparseable file must be left exactly as it was")
	}
}

func TestStoreDoesNotSaveWhenTheDomainRefuses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	err = store.Write(func(reg *bolts.Register) error {
		_, err := reg.Append(bolts.Entry{Kind: bolts.KindCut, BoltCode: "TH-NOPE", LengthMM: 1_000}, fixedNow)
		return err
	})
	if err == nil {
		t.Fatal("a cut against an unknown bolt must be refused")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("a refused write must not create the data file")
	}
}
