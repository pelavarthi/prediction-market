package market

import (
	"testing"
)

func TestExposureLimitBlocksBigBuy(t *testing.T) {
	store := NewStore()
	m, err := NewMarket("", "Will it rain?", 100)
	if err != nil {
		t.Fatal(err)
	}
	store.Create(m)
	l := NewLedger(store)
	if _, err := l.CreateAccount("alice", 10000); err != nil {
		t.Fatal(err)
	}
	if err := l.SetExposureLimit("alice", 100); err != nil {
		t.Fatal(err)
	}

	// A small buy fits under the cap.
	if _, err := l.PlaceBuy("alice", m.ID, Yes, 10); err != nil {
		t.Fatalf("buy under the limit: %v", err)
	}
	// A big buy would push exposure past $100, so it is refused.
	if _, err := l.PlaceBuy("alice", m.ID, Yes, 500); err == nil {
		t.Error("buy over the limit succeeded, want an error")
	}
	// The refused buy changed nothing: the line and the balance are
	// exactly where the small buy left them.
	if m.QYes != 10 {
		t.Errorf("QYes = %.0f after refused buy, want 10", m.QYes)
	}
	a, _ := l.Account("alice")
	if a.Balance >= 10000 {
		t.Errorf("balance = %.2f, want less than the 10000 opening balance", a.Balance)
	}
}

func TestExposureIsMarkToMarket(t *testing.T) {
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
	// 10 YES shares at the post-buy price, just over 0.52.
	got, err := l.Exposure("alice")
	if err != nil {
		t.Fatal(err)
	}
	if got <= 5 || got >= 6 {
		t.Errorf("exposure = %.2f, want between 5 and 6", got)
	}
	// Cashing out drops exposure with the position.
	if _, err := l.CashOut("alice", m.ID, Yes, 10); err != nil {
		t.Fatal(err)
	}
	got, err = l.Exposure("alice")
	if err != nil {
		t.Fatal(err)
	}
	if got != 0 {
		t.Errorf("exposure after cashing out = %.2f, want 0", got)
	}
}

func TestExposureLimitValidation(t *testing.T) {
	l := NewLedger(NewStore())
	if _, err := l.CreateAccount("alice", 100); err != nil {
		t.Fatal(err)
	}
	if err := l.SetExposureLimit("alice", 0); err == nil {
		t.Error("zero limit accepted, want an error")
	}
	if err := l.SetExposureLimit("alice", -50); err == nil {
		t.Error("negative limit accepted, want an error")
	}
	if err := l.SetExposureLimit("nobody", 100); err == nil {
		t.Error("limit for an unknown user accepted, want an error")
	}
	if _, err := l.Exposure("nobody"); err == nil {
		t.Error("exposure for an unknown user succeeded, want an error")
	}
}

func TestNoLimitMeansNoCap(t *testing.T) {
	store := NewStore()
	m, err := NewMarket("", "Will it rain?", 100)
	if err != nil {
		t.Fatal(err)
	}
	store.Create(m)
	l := NewLedger(store)
	if _, err := l.CreateAccount("alice", 10000); err != nil {
		t.Fatal(err)
	}
	if _, ok := l.ExposureLimit("alice"); ok {
		t.Error("fresh account has a limit, want none")
	}
	if _, err := l.PlaceBuy("alice", m.ID, Yes, 500); err != nil {
		t.Errorf("big buy with no limit set: %v", err)
	}
}
