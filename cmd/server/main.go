// Command server runs the prediction market HTTP server.
package main

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/pelavarthi/prediction-market/market"
)

func main() {
	store := market.NewStore()
	seed(store)
	ledger := market.NewLedger(store)

	mux := http.NewServeMux()
	mux.HandleFunc("/health", healthHandler)
	mux.HandleFunc("/markets/{id}/prices", pricesHandler(store, ledger.Feed()))

	log.Println("prediction market listening on :8080")
	log.Fatal(http.ListenAndServe(":8080", mux))
}

// seed loads one example market so the server has something to price.
func seed(s *market.Store) {
	m, err := market.NewMarket("", "Will it rain in Charlottesville on Saturday?", 100)
	if err != nil {
		log.Fatalf("seed market: %v", err)
	}
	s.Create(m)
	log.Printf("seeded market %s: %s", m.ID, m.Question)
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

// pricesHandler streams a market's live prices as server-sent events: one
// JSON tick per line, starting with the current price, then a tick after
// every trade. The stream ends when the client leaves or when the market
// settles — the final tick carries Resolved and the winner.
func pricesHandler(store *market.Store, feed *market.PriceFeed) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		m, ok := store.Get(r.PathValue("id"))
		if !ok {
			http.Error(w, "market not found", http.StatusNotFound)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming not supported", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")

		send := func(tick market.PriceTick) error {
			data, err := json.Marshal(tick)
			if err != nil {
				return err
			}
			if _, err := w.Write([]byte("data: " + string(data) + "\n\n")); err != nil {
				return err
			}
			flusher.Flush()
			return nil
		}

		// Send the current price right away, so a new watcher does not
		// wait for the next trade to learn the line.
		if err := send(m.Tick()); err != nil {
			return
		}
		ch, unsub := feed.Subscribe(m.ID)
		defer unsub()
		for {
			select {
			case <-r.Context().Done():
				return
			case tick, ok := <-ch:
				if !ok {
					return
				}
				if err := send(tick); err != nil {
					return
				}
				if tick.Resolved {
					return
				}
			}
		}
	}
}
