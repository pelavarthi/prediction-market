package main

import (
	"bufio"
	"context"
	"math"
	"net/http"
	"testing"
	"time"

	"github.com/pelavarthi/prediction-market/market"
)

// TestDemoScenario runs the whole story end to end over HTTP, the way
// demo.sh does, and checks the guarantees the market is built on: the two
// prices always add up to $1, trades move the line, a cash-out pays the
// current price, and settlement pays exactly $1 per winning share.
func TestDemoScenario(t *testing.T) {
	srv, _, _, _ := testServer(t)
	defer srv.Close()

	getJSON := func(url string, v any) {
		t.Helper()
		resp, err := http.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", url, resp.StatusCode)
		}
		decodeResp(t, resp, v)
	}

	// Alice and Bob each start with $1000.
	for _, user := range []string{"alice", "bob"} {
		resp := postJSON(t, srv.URL+"/users", map[string]any{"user_id": user, "balance": 1000})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("POST /users %s = %d, want 201", user, resp.StatusCode)
		}
		resp.Body.Close()
	}

	// A fresh market opens at 50/50.
	var mkt struct {
		ID       string  `json:"id"`
		PriceYes float64 `json:"price_yes"`
		PriceNo  float64 `json:"price_no"`
		Open     bool    `json:"open"`
	}
	resp := postJSON(t, srv.URL+"/markets", map[string]any{"question": "Will it rain?", "b": 100})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /markets = %d, want 201", resp.StatusCode)
	}
	decodeResp(t, resp, &mkt)
	if mkt.PriceYes != 0.5 || mkt.PriceNo != 0.5 {
		t.Errorf("new market prices = %.2f/%.2f, want 0.50/0.50", mkt.PriceYes, mkt.PriceNo)
	}

	buy := func(user, outcome string, shares float64) market.Order {
		t.Helper()
		var order market.Order
		resp := postJSON(t, srv.URL+"/markets/"+mkt.ID+"/buy",
			map[string]any{"user_id": user, "outcome": outcome, "shares": shares})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("POST buy %s %s %.0f = %d, want 201", user, outcome, shares, resp.StatusCode)
		}
		decodeResp(t, resp, &order)
		return order
	}

	line := func() (float64, float64) {
		t.Helper()
		var m struct {
			PriceYes float64 `json:"price_yes"`
			PriceNo  float64 `json:"price_no"`
		}
		getJSON(srv.URL+"/markets/"+mkt.ID, &m)
		return m.PriceYes, m.PriceNo
	}

	// Alice buys 20 YES: the line moves her way, and YES + NO still sum to $1.
	aliceBuy := buy("alice", "YES", 20)
	yes, no := line()
	if yes <= 0.5 {
		t.Errorf("YES price after a YES buy = %.4f, want above 0.50", yes)
	}
	if math.Abs(yes+no-1) > 1e-9 {
		t.Errorf("prices sum to %.9f, want 1", yes+no)
	}
	if aliceBuy.Total <= aliceBuy.Cost || aliceBuy.Cost <= 0 {
		t.Errorf("order total %.2f / cost %.2f, want total = cost + 1%% fee", aliceBuy.Total, aliceBuy.Cost)
	}

	// Bob buys 10 NO: the line moves back toward 50/50, still above it.
	bobBuy := buy("bob", "NO", 10)
	yes, no = line()
	if yes <= 0.5 || yes >= aliceBuy.PriceAfter {
		t.Errorf("YES price after a NO buy = %.4f, want between 0.50 and %.4f", yes, aliceBuy.PriceAfter)
	}
	if math.Abs(yes+no-1) > 1e-9 {
		t.Errorf("prices sum to %.9f, want 1", yes+no)
	}

	// Alice buys 5 more YES, then cashes out 10 of her 25 — the position
	// halves, and the cash-out pays the current price minus the fee.
	aliceBuy2 := buy("alice", "YES", 5)
	var quote market.CashOutQuote
	getJSON(srv.URL+"/markets/"+mkt.ID+"/cashout/quote?user_id=alice&outcome=YES&shares=10", &quote)
	if quote.Net <= 0 || quote.Net >= quote.Proceeds {
		t.Errorf("cash-out quote net %.2f / proceeds %.2f, want 0 < net < proceeds", quote.Net, quote.Proceeds)
	}
	var cashout market.CashOut
	resp = postJSON(t, srv.URL+"/markets/"+mkt.ID+"/cashout",
		map[string]any{"user_id": "alice", "outcome": "YES", "shares": 10})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST cash-out = %d, want 201", resp.StatusCode)
	}
	decodeResp(t, resp, &cashout)
	if cashout.Net != quote.Net {
		t.Errorf("cash-out net %.2f, want the quoted %.2f", cashout.Net, quote.Net)
	}
	var positions []market.Position
	getJSON(srv.URL+"/users/alice/positions", &positions)
	if len(positions) != 1 || positions[0].Yes != 15 {
		t.Errorf("alice positions = %+v, want 15 YES left", positions)
	}

	// Open the live price stream, then settle YES: the stream ends with a
	// resolved tick naming the winner.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/markets/"+mkt.ID+"/prices", nil)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	reader := bufio.NewReader(stream.Body)
	readTick(t, reader) // the opening snapshot

	var settlement market.Settlement
	resp = postJSON(t, srv.URL+"/markets/"+mkt.ID+"/settle", map[string]any{"winner": "YES"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST settle = %d, want 200", resp.StatusCode)
	}
	decodeResp(t, resp, &settlement)
	if settlement.Payouts["alice"] != 15 {
		t.Errorf("alice payout = %.2f, want 15.00 for her 15 remaining YES", settlement.Payouts["alice"])
	}
	if payout, ok := settlement.Payouts["bob"]; ok && payout != 0 {
		t.Errorf("bob payout = %.2f, want nothing for losing NO", payout)
	}
	final := readTick(t, reader)
	if !final.Resolved || final.Winner != market.Yes {
		t.Errorf("final tick = resolved %v winner %q, want resolved YES", final.Resolved, final.Winner)
	}

	// Every dollar reconciles: balance = start - buys + cash-out + payout.
	balance := func(user string) float64 {
		t.Helper()
		var a struct {
			Balance float64 `json:"balance"`
		}
		getJSON(srv.URL+"/users/"+user, &a)
		return a.Balance
	}
	wantAlice := 1000 - aliceBuy.Total - aliceBuy2.Total + cashout.Net + 15
	if got := balance("alice"); math.Abs(got-wantAlice) > 1e-6 {
		t.Errorf("alice balance = %.2f, want %.2f", got, wantAlice)
	}
	wantBob := 1000 - bobBuy.Total
	if got := balance("bob"); math.Abs(got-wantBob) > 1e-6 {
		t.Errorf("bob balance = %.2f, want %.2f", got, wantBob)
	}

	// Settlement closed every position and the market.
	getJSON(srv.URL+"/users/alice/positions", &positions)
	if len(positions) != 0 {
		t.Errorf("alice positions after settle = %+v, want none", positions)
	}
	getJSON(srv.URL+"/markets/"+mkt.ID, &mkt)
	if mkt.Open {
		t.Errorf("market still open after settlement")
	}
}
