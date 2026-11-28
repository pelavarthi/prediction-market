package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pelavarthi/prediction-market/market"
)

func TestHealthHandler(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	healthHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /health = %d, want 200", rec.Code)
	}
	var body map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("health body is not JSON: %v", err)
	}
	if body["status"] != "ok" {
		t.Errorf("health status = %q, want %q", body["status"], "ok")
	}
}

func TestHealthHandlerRejectsPost(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/health", nil)
	rec := httptest.NewRecorder()
	healthHandler(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /health = %d, want 405", rec.Code)
	}
}

// testPricesServer builds a server with one seeded market and a ledger, the
// way main does.
func testPricesServer(t *testing.T) (*httptest.Server, *market.Store, *market.Ledger, *market.Market) {
	t.Helper()
	store := market.NewStore()
	m, err := market.NewMarket("", "Will it rain?", 100)
	if err != nil {
		t.Fatal(err)
	}
	store.Create(m)
	ledger := market.NewLedger(store)
	mux := http.NewServeMux()
	mux.HandleFunc("/markets/{id}/prices", pricesHandler(store, ledger.Feed()))
	return httptest.NewServer(mux), store, ledger, m
}

// readTick reads one "data: {...}" line from an SSE stream, skipping the
// blank line that ends each event.
func readTick(t *testing.T, r *bufio.Reader) market.PriceTick {
	t.Helper()
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("reading SSE line: %v", err)
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		if !strings.HasPrefix(line, "data: ") {
			t.Fatalf("SSE line = %q, want a data line", line)
		}
		var tick market.PriceTick
		if err := json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data: "))), &tick); err != nil {
			t.Fatalf("tick is not JSON: %v", err)
		}
		return tick
	}
}

func TestPricesHandlerStreamsCurrentPrice(t *testing.T) {
	srv, _, _, m := testPricesServer(t)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/markets/"+m.ID+"/prices", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /markets/%s/prices = %d, want 200", m.ID, resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("content type = %q, want text/event-stream", ct)
	}
	tick := readTick(t, bufio.NewReader(resp.Body))
	if tick.MarketID != m.ID {
		t.Errorf("tick market = %q, want %q", tick.MarketID, m.ID)
	}
	if tick.PriceYes != 0.5 || tick.PriceNo != 0.5 {
		t.Errorf("tick prices = %.2f/%.2f, want 0.50/0.50 for a fresh market", tick.PriceYes, tick.PriceNo)
	}
}

func TestPricesHandlerStreamsTradeTicks(t *testing.T) {
	srv, _, l, m := testPricesServer(t)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/markets/"+m.ID+"/prices", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	readTick(t, reader) // the opening snapshot

	if _, err := l.CreateAccount("alice", 1000); err != nil {
		t.Fatal(err)
	}
	if _, err := l.PlaceBuy("alice", m.ID, market.Yes, 10); err != nil {
		t.Fatal(err)
	}
	tick := readTick(t, reader)
	if tick.PriceYes <= 0.5 {
		t.Errorf("tick after a YES buy = %.4f, want above 0.50", tick.PriceYes)
	}
	if tick.QYes != 10 {
		t.Errorf("tick QYes = %.0f, want 10", tick.QYes)
	}
}

func TestPricesHandlerUnknownMarket(t *testing.T) {
	srv, _, _, _ := testPricesServer(t)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/markets/no-such-market/prices")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("GET unknown market prices = %d, want 404", resp.StatusCode)
	}
}

func TestPricesHandlerRejectsPost(t *testing.T) {
	srv, _, _, m := testPricesServer(t)
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/markets/"+m.ID+"/prices", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST prices = %d, want 405", resp.StatusCode)
	}
}
