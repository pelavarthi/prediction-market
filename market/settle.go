package market

import (
	"fmt"
	"time"
)

// PayoutPerShare is what one winning share pays at settlement: $1.
const PayoutPerShare = 1.0

// Settlement is the record of a resolved market: who won and what each
// holder of the winning side was paid.
type Settlement struct {
	MarketID  string             `json:"market_id"`
	Winner    Outcome            `json:"winner"`
	Payouts   map[string]float64 `json:"payouts"` // userID -> dollars paid
	Total     float64            `json:"total"`
	SettledAt time.Time          `json:"settled_at"`
}

// Settle resolves a market and pays out $1 per winning share. Losing shares
// are worth nothing, and every position in the market is closed out, so
// nobody can keep trading a settled market. Settlement works on an expired
// market too — expiry stops trading, and settling is what follows it.
func (l *Ledger) Settle(marketID string, winner Outcome) (*Settlement, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	m, ok := l.store.Get(marketID)
	if !ok {
		return nil, fmt.Errorf("market: unknown market %q", marketID)
	}
	if err := m.Settle(winner); err != nil {
		return nil, err
	}

	s := &Settlement{
		MarketID:  marketID,
		Winner:    winner,
		Payouts:   make(map[string]float64),
		SettledAt: time.Now().UTC(),
	}
	for _, a := range l.accounts {
		pos := a.Positions[marketID]
		if pos == nil {
			continue
		}
		if won := pos.Shares(winner); won > 0 {
			payout := won * PayoutPerShare
			a.Balance += payout
			a.record("settle", payout)
			s.Payouts[a.UserID] = payout
			s.Total += payout
		}
		// Close the position either way: winners got paid, losers are
		// worth nothing, and the market is done.
		delete(a.Positions, marketID)
	}
	l.feed.Publish(m.Tick())
	return s, nil
}
