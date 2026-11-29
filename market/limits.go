package market

import (
	"fmt"
)

// Exposure is a user's total money at risk: the mark-to-market value of
// every position, each side priced at the line right now. A user with no
// positions has zero exposure.
func (l *Ledger) Exposure(userID string) (float64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.accounts[userID]
	if !ok {
		return 0, fmt.Errorf("market: unknown user %q", userID)
	}
	return l.exposureLocked(a), nil
}

// SetExposureLimit caps how much a user can have at risk across all their
// positions. Buys that would push them past it are rejected. A user with
// no limit set can trade freely.
func (l *Ledger) SetExposureLimit(userID string, max float64) error {
	if max <= 0 {
		return fmt.Errorf("market: exposure limit must be positive, got %.4g", max)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.accounts[userID]; !ok {
		return fmt.Errorf("market: unknown user %q", userID)
	}
	l.limits[userID] = max
	return nil
}

// ExposureLimit returns a user's cap, or false if they have none.
func (l *Ledger) ExposureLimit(userID string) (float64, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	max, ok := l.limits[userID]
	return max, ok
}

// exposureLocked sums the current value of an account's positions. It
// assumes the ledger mutex is held.
func (l *Ledger) exposureLocked(a *Account) float64 {
	total := 0.0
	for marketID, pos := range a.Positions {
		m, ok := l.store.Get(marketID)
		if !ok {
			continue
		}
		total += pos.Yes*m.priceYes() + pos.No*(1-m.priceYes())
	}
	return total
}

// checkExposure rejects a buy that would push a user past their limit.
// The new trade counts at its cost, on top of the current value of their
// positions. It assumes the ledger mutex is held.
func (l *Ledger) checkExposure(a *Account, cost float64) error {
	max, ok := l.limits[a.UserID]
	if !ok {
		return nil
	}
	after := l.exposureLocked(a) + cost
	if after > max {
		return fmt.Errorf("market: buy would push exposure to %.2f, over the %.2f limit for %q", after, max, a.UserID)
	}
	return nil
}
