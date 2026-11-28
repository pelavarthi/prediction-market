package market

import (
	"testing"
	"time"
)

func TestFeedTickArrivesAfterBuy(t *testing.T) {
	l, m := setupLedger(t)
	ch, unsub := l.Feed().Subscribe(m.ID)
	defer unsub()
	before, _ := m.Price(Yes)

	if _, err := l.PlaceBuy("alice", m.ID, Yes, 10); err != nil {
		t.Fatal(err)
	}
	select {
	case tick := <-ch:
		if tick.MarketID != m.ID {
			t.Errorf("tick market = %q, want %q", tick.MarketID, m.ID)
		}
		if tick.PriceYes <= before {
			t.Errorf("tick price = %.4f, want above %.4f after a YES buy", tick.PriceYes, before)
		}
		if tick.QYes != 10 || tick.QNo != 0 {
			t.Errorf("tick quantities = %.0f/%.0f, want 10/0", tick.QYes, tick.QNo)
		}
		if tick.Resolved {
			t.Error("tick should not be resolved: the market is still open")
		}
	case <-time.After(time.Second):
		t.Error("no tick arrived after the buy")
	}
}

func TestFeedTickArrivesAfterCashOut(t *testing.T) {
	l, m := setupLedger(t)
	if _, err := l.PlaceBuy("alice", m.ID, Yes, 10); err != nil {
		t.Fatal(err)
	}
	ch, unsub := l.Feed().Subscribe(m.ID)
	defer unsub()
	before, _ := m.Price(Yes)

	if _, err := l.CashOut("alice", m.ID, Yes, 5); err != nil {
		t.Fatal(err)
	}
	select {
	case tick := <-ch:
		if tick.PriceYes >= before {
			t.Errorf("tick price = %.4f, want below %.4f after selling YES back", tick.PriceYes, before)
		}
		if tick.QYes != 5 {
			t.Errorf("tick QYes = %.0f, want 5 after selling half back", tick.QYes)
		}
	case <-time.After(time.Second):
		t.Error("no tick arrived after the cash-out")
	}
}

func TestFeedReachesEverySubscriber(t *testing.T) {
	l, m := setupLedger(t)
	ch1, unsub1 := l.Feed().Subscribe(m.ID)
	defer unsub1()
	ch2, unsub2 := l.Feed().Subscribe(m.ID)
	defer unsub2()

	if _, err := l.PlaceBuy("alice", m.ID, No, 5); err != nil {
		t.Fatal(err)
	}
	for i, ch := range []<-chan PriceTick{ch1, ch2} {
		select {
		case tick := <-ch:
			if tick.QNo != 5 {
				t.Errorf("subscriber %d tick QNo = %.0f, want 5", i+1, tick.QNo)
			}
		case <-time.After(time.Second):
			t.Errorf("subscriber %d got no tick", i+1)
		}
	}
}

func TestFeedUnsubscribeStopsTicks(t *testing.T) {
	l, m := setupLedger(t)
	ch, unsub := l.Feed().Subscribe(m.ID)
	unsub()

	if _, err := l.PlaceBuy("alice", m.ID, Yes, 5); err != nil {
		t.Fatal(err)
	}
	select {
	case _, ok := <-ch:
		if ok {
			t.Error("unsubscribed watcher should not receive ticks")
		}
		// Channel closed: unsubscribe worked.
	case <-time.After(time.Second):
		t.Error("unsubscribed channel should be closed, not left hanging")
	}
}

func TestFeedIgnoresOtherMarkets(t *testing.T) {
	l, m := setupLedger(t)
	other, err := NewMarket("", "Will it snow?", 100)
	if err != nil {
		t.Fatal(err)
	}
	l.store.Create(other)

	ch, unsub := l.Feed().Subscribe(m.ID)
	defer unsub()
	if _, err := l.PlaceBuy("alice", other.ID, Yes, 5); err != nil {
		t.Fatal(err)
	}
	select {
	case tick := <-ch:
		t.Errorf("got a tick for the wrong market: %+v", tick)
	case <-time.After(50 * time.Millisecond):
		// Nothing arrived: the tick went to the other market's watchers.
	}
}
