package market

import (
	"math"
	"testing"
	"time"
)

// setupSettledLedger builds a ledger where alice holds 10 YES and bob
// holds 10 NO in one market.
func setupSettledLedger(t *testing.T) (*Ledger, *Market) {
	t.Helper()
	l, m := setupLedger(t)
	if _, err := l.CreateAccount("bob", 1000); err != nil {
		t.Fatal(err)
	}
	if _, err := l.PlaceBuy("alice", m.ID, Yes, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := l.PlaceBuy("bob", m.ID, No, 10); err != nil {
		t.Fatal(err)
	}
	return l, m
}

func TestSettlePaysOneDollarPerWinningShare(t *testing.T) {
	l, m := setupSettledLedger(t)
	// Snapshot the balances as plain numbers: Account returns a pointer to
	// the live account, so reading them after settling would see the payout.
	aliceAcct, _ := l.Account("alice")
	aliceBefore := aliceAcct.Balance
	bobAcct, _ := l.Account("bob")
	bobBefore := bobAcct.Balance

	s, err := l.Settle(m.ID, Yes)
	if err != nil {
		t.Fatal(err)
	}
	if s.Winner != Yes || s.Total != 10 {
		t.Errorf("settlement = winner %s total %.2f, want YES total 10", s.Winner, s.Total)
	}
	if s.Payouts["alice"] != 10 {
		t.Errorf("alice payout = %.2f, want 10", s.Payouts["alice"])
	}
	if _, ok := s.Payouts["bob"]; ok {
		t.Errorf("bob held NO shares and should get nothing, got %.2f", s.Payouts["bob"])
	}

	aliceAfter, _ := l.Account("alice")
	if want := aliceBefore + 10; math.Abs(aliceAfter.Balance-want) > 1e-9 {
		t.Errorf("alice balance = %.4f, want %.4f", aliceAfter.Balance, want)
	}
	bobAfter, _ := l.Account("bob")
	if bobAfter.Balance != bobBefore {
		t.Errorf("bob balance = %.4f, want unchanged %.4f", bobAfter.Balance, bobBefore)
	}
	if _, ok := l.Position("alice", m.ID); ok {
		t.Error("alice's position should be closed out after settlement")
	}
	if _, ok := l.Position("bob", m.ID); ok {
		t.Error("bob's position should be closed out after settlement")
	}
	if m.Open || !m.Resolved || m.Winner != Yes {
		t.Errorf("market = open %v resolved %v winner %s, want closed, resolved, YES", m.Open, m.Resolved, m.Winner)
	}
	if last := aliceAfter.Ledger[len(aliceAfter.Ledger)-1]; last.Kind != "settle" || last.Amount != 10 {
		t.Errorf("last ledger entry = %+v, want a settle entry of 10", last)
	}
}

func TestSettleTwiceErrors(t *testing.T) {
	l, m := setupSettledLedger(t)
	aliceAcct, _ := l.Account("alice")
	aliceBefore := aliceAcct.Balance
	if _, err := l.Settle(m.ID, Yes); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Settle(m.ID, No); err == nil {
		t.Error("settling a settled market should fail")
	}
	// No second payout: alice's balance must not move again.
	aliceAfter, _ := l.Account("alice")
	if aliceAfter.Balance != aliceBefore+10 {
		t.Errorf("alice balance = %.4f, want one payout of 10 only", aliceAfter.Balance)
	}
}

func TestSettleUnknownOutcomeErrors(t *testing.T) {
	l, m := setupLedger(t)
	if _, err := l.Settle(m.ID, "MAYBE"); err == nil {
		t.Error("settling on an unknown outcome should fail")
	}
	if m.Resolved {
		t.Error("failed settle must not resolve the market")
	}
}

func TestSettleUnknownMarketErrors(t *testing.T) {
	l, _ := setupLedger(t)
	if _, err := l.Settle("no-such-market", Yes); err == nil {
		t.Error("settling an unknown market should fail")
	}
}

func TestSettleClosesMarketToTrading(t *testing.T) {
	l, m := setupSettledLedger(t)
	if _, err := l.Settle(m.ID, No); err != nil {
		t.Fatal(err)
	}
	if _, err := l.PlaceBuy("alice", m.ID, Yes, 1); err == nil {
		t.Error("buying on a settled market should fail")
	}
	if _, err := l.CashOut("alice", m.ID, Yes, 1); err == nil {
		t.Error("cashing out of a settled market should fail")
	}
}

func TestExpiredMarketRejectsTradingButStillSettles(t *testing.T) {
	l, m := setupLedger(t)
	m.ExpiresAt = time.Now().UTC().Add(-time.Minute)
	if !m.Expired() {
		t.Fatal("market with a past expiry should report expired")
	}
	if _, err := l.PlaceBuy("alice", m.ID, Yes, 5); err == nil {
		t.Error("buying on an expired market should fail")
	}
	if _, err := l.QuoteCashOut("alice", m.ID, Yes, 1); err == nil {
		t.Error("quoting a cash-out on an expired market should fail")
	}
	// Expiry stops trading, not settlement: the operator still resolves it.
	s, err := l.Settle(m.ID, Yes)
	if err != nil {
		t.Fatalf("settling an expired market should work: %v", err)
	}
	if s.Total != 0 {
		t.Errorf("no positions, so total payout should be 0, got %.2f", s.Total)
	}
}

func TestUnexpiredMarketTradesNormally(t *testing.T) {
	l, m := setupLedger(t)
	m.ExpiresAt = time.Now().UTC().Add(time.Hour)
	if m.Expired() {
		t.Fatal("market with a future expiry should not report expired")
	}
	if _, err := l.PlaceBuy("alice", m.ID, Yes, 5); err != nil {
		t.Fatalf("buying before expiry should work: %v", err)
	}
}

func TestSettlePublishesFinalTick(t *testing.T) {
	l, m := setupSettledLedger(t)
	ch, unsub := l.Feed().Subscribe(m.ID)
	defer unsub()
	if _, err := l.Settle(m.ID, Yes); err != nil {
		t.Fatal(err)
	}
	select {
	case tick := <-ch:
		if !tick.Resolved || tick.Winner != Yes {
			t.Errorf("final tick = resolved %v winner %s, want resolved YES", tick.Resolved, tick.Winner)
		}
	case <-time.After(time.Second):
		t.Error("no tick arrived after settlement")
	}
}
