// Package market holds the core model for a binary prediction market:
// the market itself, its LMSR pricing, and the in-memory store.
package market

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// Outcome is one side of a binary market.
type Outcome string

const (
	Yes Outcome = "YES"
	No  Outcome = "NO"
)

// Market is a single binary event market. Prices are set by a logarithmic
// market scoring rule (LMSR) market maker: it tracks how many YES and NO
// shares are outstanding (QYes, QNo) and a liquidity parameter b, and the
// price of each side is the softmax of the quantities.
type Market struct {
	ID        string    `json:"id"`
	Question  string    `json:"question"`
	B         float64   `json:"b"`     // liquidity: small b moves the line fast, large b moves it slowly
	QYes      float64   `json:"q_yes"` // YES shares outstanding
	QNo       float64   `json:"q_no"`  // NO shares outstanding
	Open      bool      `json:"open"`
	ExpiresAt time.Time `json:"expires_at,omitempty"` // zero means the market never expires
	Resolved  bool      `json:"resolved"`             // true once the market has settled
	Winner    Outcome   `json:"winner,omitempty"`     // set once the market settles
	CreatedAt time.Time `json:"created_at"`
}

// NewMarket validates its inputs and returns a market priced 50/50.
func NewMarket(id, question string, b float64) (*Market, error) {
	if question == "" {
		return nil, errors.New("market: question must not be empty")
	}
	if b <= 0 {
		return nil, errors.New("market: liquidity b must be positive")
	}
	return &Market{
		ID:        id,
		Question:  question,
		B:         b,
		Open:      true,
		CreatedAt: time.Now().UTC(),
	}, nil
}

// Expired reports whether the market has passed its expiry time. A market
// with no expiry never expires. Trading stops at expiry; the market then
// waits for settlement.
func (m *Market) Expired() bool {
	return !m.ExpiresAt.IsZero() && time.Now().UTC().After(m.ExpiresAt)
}

// Settle resolves the market on the winning outcome and closes it. Once
// settled the market never trades again; paying out the winners is the
// ledger's job.
func (m *Market) Settle(winner Outcome) error {
	switch winner {
	case Yes, No:
	default:
		return fmt.Errorf("market: unknown outcome %q", winner)
	}
	if m.Resolved {
		return fmt.Errorf("market: market %q already settled on %s", m.ID, m.Winner)
	}
	m.Resolved = true
	m.Winner = winner
	m.Open = false
	return nil
}

// Tick snapshots the market's current prices for the live feed.
func (m *Market) Tick() PriceTick {
	return PriceTick{
		MarketID: m.ID,
		PriceYes: m.priceYes(),
		PriceNo:  1 - m.priceYes(),
		QYes:     m.QYes,
		QNo:      m.QNo,
		Resolved: m.Resolved,
		Winner:   m.Winner,
		At:       time.Now().UTC(),
	}
}

// Price returns the current price of an outcome, between 0 and 1.
// It is the LMSR price: exp(q/b) over the sum of both sides, so the two
// prices always add up to 1.
func (m *Market) Price(o Outcome) (float64, error) {
	switch o {
	case Yes:
		return m.priceYes(), nil
	case No:
		return 1 - m.priceYes(), nil
	default:
		return 0, fmt.Errorf("market: unknown outcome %q", o)
	}
}

func (m *Market) priceYes() float64 {
	// 1 / (1 + exp((qNo - qYes) / b)): the stable form of the softmax,
	// so large quantities never overflow.
	return 1 / (1 + math.Exp((m.QNo-m.QYes)/m.B))
}

// Cost is the LMSR cost function C(q): what the market maker charges for
// the current quantities. Buying shares costs C(after) - C(before), which
// is how the line moves with order flow.
func (m *Market) Cost() float64 {
	return cost(m.QYes, m.QNo, m.B)
}

func cost(qYes, qNo, b float64) float64 {
	// b * ln(exp(qYes/b) + exp(qNo/b)), computed with the max trick so
	// large quantities don't overflow.
	top := math.Max(qYes, qNo)
	return top + b*math.Log(math.Exp((qYes-top)/b)+math.Exp((qNo-top)/b))
}
