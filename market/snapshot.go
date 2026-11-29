package market

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// snapshot is the whole book in one JSON file: every market, account,
// order, and cash-out, plus the id counters, so a restart picks up exactly
// where the server left off. The live price feed is not saved — it has no
// state worth keeping, since watchers resubscribe and get a fresh tick.
type snapshot struct {
	Markets      []*Market          `json:"markets"`
	Accounts     []*Account         `json:"accounts"`
	Orders       []*Order           `json:"orders"`
	CashOuts     []*CashOut         `json:"cashouts"`
	Limits       map[string]float64 `json:"limits,omitempty"`
	NextMarketID int                `json:"next_market_id"`
	NextLedgerID int                `json:"next_ledger_id"`
}

// Save writes the book to path. It writes to a temp file and renames it
// into place, so a crash mid-write never leaves a half-written book.
func (l *Ledger) Save(path string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	markets, nextMarket := l.store.snapshot()
	accounts := make([]*Account, 0, len(l.accounts))
	for _, a := range l.accounts {
		accounts = append(accounts, a)
	}
	sort.Slice(accounts, func(i, j int) bool { return accounts[i].UserID < accounts[j].UserID })
	snap := snapshot{
		Markets:      markets,
		Accounts:     accounts,
		Orders:       l.orders,
		CashOuts:     l.cashouts,
		Limits:       l.limits,
		NextMarketID: nextMarket,
		NextLedgerID: l.nextID,
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fmt.Errorf("market: snapshot: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("market: snapshot: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("market: snapshot: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("market: snapshot: %w", err)
	}
	return nil
}

// Load replaces the book with the snapshot stored at path: markets, accounts,
// orders, cash-outs, exposure limits, and both id counters.
func (l *Ledger) Load(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("market: load snapshot: %w", err)
	}
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return fmt.Errorf("market: load snapshot: %w", err)
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	l.store.restore(snap.Markets, snap.NextMarketID)
	l.accounts = make(map[string]*Account, len(snap.Accounts))
	for _, a := range snap.Accounts {
		if a.Positions == nil {
			a.Positions = make(map[string]*Position)
		}
		l.accounts[a.UserID] = a
	}
	l.orders = snap.Orders
	l.cashouts = snap.CashOuts
	l.limits = snap.Limits
	if l.limits == nil {
		l.limits = make(map[string]float64)
	}
	l.nextID = snap.NextLedgerID
	return nil
}

// snapshot returns the store's markets in creation order plus its next id,
// for persistence.
func (s *Store) snapshot() ([]*Market, int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Market, len(s.order))
	copy(out, s.order)
	return out, s.nextID
}

// restore replaces the store's contents with a saved snapshot.
func (s *Store) restore(markets []*Market, nextID int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.markets = make(map[string]*Market, len(markets))
	s.order = nil
	for _, m := range markets {
		s.markets[m.ID] = m
		s.order = append(s.order, m)
	}
	s.nextID = nextID
}
