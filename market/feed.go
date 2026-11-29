package market

import (
	"sync"
	"time"
)

// PriceTick is one snapshot of a market's line: the two prices and the
// quantities behind them. The feed sends one after every trade, and a final
// one when the market settles.
type PriceTick struct {
	MarketID string    `json:"market_id"`
	PriceYes float64   `json:"price_yes"`
	PriceNo  float64   `json:"price_no"`
	QYes     float64   `json:"q_yes"`
	QNo      float64   `json:"q_no"`
	Resolved bool      `json:"resolved"`
	Winner   Outcome   `json:"winner,omitempty"`
	At       time.Time `json:"at"`
}

// PriceFeed is a tiny pub/sub hub for live prices. Watchers subscribe to
// one market and get a tick every time its line moves. Each subscriber has
// a buffered channel, and publishing never blocks: a watcher that falls
// behind simply misses a tick instead of holding up the market.
type PriceFeed struct {
	mu   sync.Mutex
	subs map[string]map[chan PriceTick]struct{}
}

// NewPriceFeed returns an empty feed.
func NewPriceFeed() *PriceFeed {
	return &PriceFeed{subs: make(map[string]map[chan PriceTick]struct{})}
}

// Subscribe returns a channel of ticks for a market, plus an unsubscribe
// function. Call it when the watcher leaves, so its channel is closed and
// the feed stops holding on to it.
func (f *PriceFeed) Subscribe(marketID string) (<-chan PriceTick, func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ch := make(chan PriceTick, 16)
	set := f.subs[marketID]
	if set == nil {
		set = make(map[chan PriceTick]struct{})
		f.subs[marketID] = set
	}
	set[ch] = struct{}{}
	var once sync.Once
	unsub := func() {
		once.Do(func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			delete(f.subs[marketID], ch)
			close(ch)
		})
	}
	return ch, unsub
}

// Publish sends a tick to every subscriber of its market. A full channel
// is skipped, never waited on.
func (f *PriceFeed) Publish(tick PriceTick) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for ch := range f.subs[tick.MarketID] {
		select {
		case ch <- tick:
		default:
		}
	}
}
