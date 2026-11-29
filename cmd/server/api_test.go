package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/pelavarthi/prediction-market/market"
)

// testServer builds the full API over a fresh book, saving snapshots to a
// temp dir.
func testServer(t *testing.T) (*httptest.Server, *market.Store, *market.Ledger, string) {
	t.Helper()
	store := market.NewStore()
	ledger := market.NewLedger(store)
	dataPath := filepath.Join(t.TempDir(), "book.json")
	srv := newServer(store, ledger, dataPath)
	return httptest.NewServer(srv.routes()), store, ledger, dataPath
}

func postJSON(t *testing.T, url string, body any) *http.Response {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(url, "application/json", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func decodeResp(t *testing.T, resp *http.Response, v any) {
	t.Helper()
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}
}

// TestAPIFlow walks the whole demo: sign up, create a market, buy, check
// the position, quote and place a cash-out, then settle.
func TestAPIFlow(t *testing.T) {
	srv, _, _, _ := testServer(t)
	defer srv.Close()

	// Sign up.
	resp := postJSON(t, srv.URL+"/users", map[string]any{"user_id": "alice", "balance": 1000})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /users = %d, want 201", resp.StatusCode)
	}
	resp.Body.Close()

	// Create a market.
	var created struct {
		ID       string  `json:"id"`
		PriceYes float64 `json:"price_yes"`
	}
	resp = postJSON(t, srv.URL+"/markets", map[string]any{"question": "Will it rain?", "b": 100})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /markets = %d, want 201", resp.StatusCode)
	}
	decodeResp(t, resp, &created)
	if created.PriceYes != 0.5 {
		t.Errorf("new market YES price = %.2f, want 0.50", created.PriceYes)
	}

	// Buy 10 YES.
	var order struct {
		ID     string  `json:"id"`
		Shares float64 `json:"shares"`
		Total  float64 `json:"total"`
	}
	resp = postJSON(t, srv.URL+"/markets/"+created.ID+"/buy",
		map[string]any{"user_id": "alice", "outcome": "YES", "shares": 10})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST buy = %d, want 201", resp.StatusCode)
	}
	decodeResp(t, resp, &order)
	if order.Shares != 10 || order.Total <= 0 {
		t.Errorf("order = %+v, want 10 shares with a positive total", order)
	}

	// The position shows up.
	resp, err := http.Get(srv.URL + "/users/alice/positions")
	if err != nil {
		t.Fatal(err)
	}
	var positions []market.Position
	decodeResp(t, resp, &positions)
	if len(positions) != 1 || positions[0].Yes != 10 {
		t.Errorf("positions = %+v, want one position with 10 YES", positions)
	}

	// Quote a cash-out of half the shares, then place it.
	resp, err = http.Get(srv.URL + "/markets/" + created.ID + "/cashout/quote?user_id=alice&outcome=YES&shares=5")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET cash-out quote = %d, want 200", resp.StatusCode)
	}
	var quote market.CashOutQuote
	decodeResp(t, resp, &quote)
	if quote.Net <= 0 {
		t.Errorf("quote net = %.2f, want positive", quote.Net)
	}
	resp = postJSON(t, srv.URL+"/markets/"+created.ID+"/cashout",
		map[string]any{"user_id": "alice", "outcome": "YES", "shares": 5})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST cash-out = %d, want 201", resp.StatusCode)
	}
	resp.Body.Close()

	// Settle YES: the 5 remaining shares pay $1 each.
	var settlement market.Settlement
	resp = postJSON(t, srv.URL+"/markets/"+created.ID+"/settle", map[string]any{"winner": "YES"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST settle = %d, want 200", resp.StatusCode)
	}
	decodeResp(t, resp, &settlement)
	if settlement.Payouts["alice"] != 5 {
		t.Errorf("alice payout = %.2f, want 5.00", settlement.Payouts["alice"])
	}
}

func TestAPIRejectsBadTrade(t *testing.T) {
	srv, _, _, _ := testServer(t)
	defer srv.Close()

	// Buying on a market that does not exist.
	resp := postJSON(t, srv.URL+"/markets/nope/buy",
		map[string]any{"user_id": "alice", "outcome": "YES", "shares": 10})
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("POST buy on unknown market = %d, want 400", resp.StatusCode)
	}
	resp.Body.Close()

	// A market with no liquidity parameter.
	resp = postJSON(t, srv.URL+"/markets", map[string]any{"question": "No b?", "b": 0})
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("POST market with b=0 = %d, want 400", resp.StatusCode)
	}
	resp.Body.Close()

	// An unknown user.
	resp, err := http.Get(srv.URL + "/users/nobody")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("GET unknown user = %d, want 404", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestAPIExposureLimit(t *testing.T) {
	srv, _, _, _ := testServer(t)
	defer srv.Close()

	postJSON(t, srv.URL+"/users", map[string]any{"user_id": "alice", "balance": 10000}).Body.Close()
	var created struct {
		ID string `json:"id"`
	}
	resp := postJSON(t, srv.URL+"/markets", map[string]any{"question": "Will it rain?", "b": 100})
	decodeResp(t, resp, &created)

	// Cap alice at $10 of exposure.
	resp = postJSON(t, srv.URL+"/users/alice/limit", map[string]any{"max": 10})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST limit = %d, want 200", resp.StatusCode)
	}
	resp.Body.Close()

	// A buy that fits the cap goes through; one that blows it is refused.
	resp = postJSON(t, srv.URL+"/markets/"+created.ID+"/buy",
		map[string]any{"user_id": "alice", "outcome": "YES", "shares": 10})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("small buy under the limit = %d, want 201", resp.StatusCode)
	}
	resp.Body.Close()
	resp = postJSON(t, srv.URL+"/markets/"+created.ID+"/buy",
		map[string]any{"user_id": "alice", "outcome": "YES", "shares": 500})
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("big buy over the limit = %d, want 400", resp.StatusCode)
	}
	resp.Body.Close()
}

// TestAPIPersistence restarts the server on the same snapshot file and
// checks the book survived: the market, the account, and the position.
func TestAPIPersistence(t *testing.T) {
	srv, store, ledger, dataPath := testServer(t)
	postJSON(t, srv.URL+"/users", map[string]any{"user_id": "alice", "balance": 1000}).Body.Close()
	var created struct {
		ID string `json:"id"`
	}
	resp := postJSON(t, srv.URL+"/markets", map[string]any{"question": "Will it rain?", "b": 100})
	decodeResp(t, resp, &created)
	resp = postJSON(t, srv.URL+"/markets/"+created.ID+"/buy",
		map[string]any{"user_id": "alice", "outcome": "YES", "shares": 10})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST buy = %d, want 201", resp.StatusCode)
	}
	resp.Body.Close()
	srv.Close()

	// Restart on the same snapshot file.
	freshStore := market.NewStore()
	freshLedger := market.NewLedger(freshStore)
	if err := freshLedger.Load(dataPath); err != nil {
		t.Fatalf("Load after restart: %v", err)
	}
	_ = store
	_ = ledger
	m, ok := freshStore.Get(created.ID)
	if !ok {
		t.Fatalf("restarted server lost market %s", created.ID)
	}
	if m.QYes != 10 {
		t.Errorf("restarted QYes = %.0f, want 10", m.QYes)
	}
	pos, ok := freshLedger.Position("alice", created.ID)
	if !ok || pos.Yes != 10 {
		t.Errorf("restarted position = %+v, want 10 YES", pos)
	}
}
