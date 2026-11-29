package market

import (
	"os"
	"path/filepath"
	"testing"
)

// snapshotBook builds a ledger with a market, an account, a buy, and a
// cash-out, so the round-trip test has a full book to save.
func snapshotBook(t *testing.T) *Ledger {
	t.Helper()
	store := NewStore()
	m, err := NewMarket("", "Will it rain?", 100)
	if err != nil {
		t.Fatal(err)
	}
	store.Create(m)
	l := NewLedger(store)
	if _, err := l.CreateAccount("alice", 1000); err != nil {
		t.Fatal(err)
	}
	if _, err := l.PlaceBuy("alice", m.ID, Yes, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := l.CashOut("alice", m.ID, Yes, 4); err != nil {
		t.Fatal(err)
	}
	if err := l.SetExposureLimit("alice", 500); err != nil {
		t.Fatal(err)
	}
	return l
}

func TestSnapshotRoundTrip(t *testing.T) {
	l := snapshotBook(t)
	path := filepath.Join(t.TempDir(), "book.json")
	if err := l.Save(path); err != nil {
		t.Fatalf("Save: %v", err)
	}

	fresh := NewLedger(NewStore())
	if err := fresh.Load(path); err != nil {
		t.Fatalf("Load: %v", err)
	}

	// The market kept its line: 10 bought, 4 sold back.
	markets := fresh.store.List()
	if len(markets) != 1 {
		t.Fatalf("loaded %d markets, want 1", len(markets))
	}
	if markets[0].QYes != 6 {
		t.Errorf("loaded QYes = %.0f, want 6", markets[0].QYes)
	}
	if p, _ := markets[0].Price(Yes); p <= 0.5 {
		t.Errorf("loaded YES price = %.4f, want above 0.50", p)
	}

	// The account kept its balance, position, and ledger.
	a, ok := fresh.Account("alice")
	if !ok {
		t.Fatal("loaded book has no alice account")
	}
	orig, _ := l.Account("alice")
	if a.Balance != orig.Balance {
		t.Errorf("loaded balance = %.2f, want %.2f", a.Balance, orig.Balance)
	}
	pos, ok := fresh.Position("alice", markets[0].ID)
	if !ok || pos.Yes != 6 {
		t.Errorf("loaded position = %+v, want 6 YES shares", pos)
	}
	if len(a.Ledger) != len(orig.Ledger) {
		t.Errorf("loaded ledger has %d entries, want %d", len(a.Ledger), len(orig.Ledger))
	}

	// Orders, cash-outs, and the exposure limit survived too.
	if orders := fresh.Orders("alice"); len(orders) != 1 {
		t.Errorf("loaded %d orders, want 1", len(orders))
	}
	if cashouts := fresh.CashOuts("alice"); len(cashouts) != 1 {
		t.Errorf("loaded %d cash-outs, want 1", len(cashouts))
	}
	if max, ok := fresh.ExposureLimit("alice"); !ok || max != 500 {
		t.Errorf("loaded exposure limit = %.0f (set %v), want 500", max, ok)
	}

	// Trading resumes on the loaded book, with fresh ids.
	m := markets[0]
	if _, err := fresh.PlaceBuy("alice", m.ID, Yes, 5); err != nil {
		t.Fatalf("buy after load: %v", err)
	}
	if orders := fresh.Orders("alice"); len(orders) != 2 || orders[1].ID != "ord-3" {
		t.Errorf("second order after load = %+v, want ord-3", orders[1])
	}
	if got := m.QYes; got != 11 {
		t.Errorf("QYes after resumed buy = %.0f, want 11", got)
	}
}

func TestSnapshotLoadMissingFile(t *testing.T) {
	l := NewLedger(NewStore())
	if err := l.Load(filepath.Join(t.TempDir(), "nope.json")); err == nil {
		t.Error("Load of a missing file succeeded, want an error")
	}
}

func TestSnapshotLoadCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	l := NewLedger(NewStore())
	if err := l.Load(path); err == nil {
		t.Error("Load of a corrupt file succeeded, want an error")
	}
}
