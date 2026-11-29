// The REST API: markets, orders, positions, and cash-out over HTTP.
// Every handler answers JSON; every mutation saves the book to disk, so a
// restart picks up where the server left off.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/pelavarthi/prediction-market/market"
)

// server holds the book and where its snapshot lives.
type server struct {
	store    *market.Store
	ledger   *market.Ledger
	dataPath string
}

func newServer(store *market.Store, ledger *market.Ledger, dataPath string) *server {
	return &server{store: store, ledger: ledger, dataPath: dataPath}
}

// routes registers every endpoint.
func (s *server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", healthHandler)
	mux.HandleFunc("GET /markets", s.listMarkets)
	mux.HandleFunc("POST /markets", s.createMarket)
	mux.HandleFunc("GET /markets/{id}", s.getMarket)
	mux.HandleFunc("POST /markets/{id}/buy", s.buy)
	mux.HandleFunc("POST /markets/{id}/cashout", s.cashOut)
	mux.HandleFunc("GET /markets/{id}/cashout/quote", s.cashOutQuote)
	mux.HandleFunc("POST /markets/{id}/settle", s.settle)
	mux.HandleFunc("GET /markets/{id}/prices", pricesHandler(s.store, s.ledger.Feed()))
	mux.HandleFunc("POST /users", s.createUser)
	mux.HandleFunc("GET /users/{id}", s.getUser)
	mux.HandleFunc("POST /users/{id}/deposit", s.deposit)
	mux.HandleFunc("POST /users/{id}/limit", s.setLimit)
	mux.HandleFunc("GET /users/{id}/positions", s.listPositions)
	mux.HandleFunc("GET /users/{id}/orders", s.listOrders)
	mux.HandleFunc("GET /users/{id}/cashouts", s.listCashOuts)
	return mux
}

// save persists the book after a mutation. A failed save is logged, not
// fatal: the trade already happened, and the next mutation retries.
func (s *server) save() {
	if err := s.ledger.Save(s.dataPath); err != nil {
		log.Printf("save snapshot: %v", err)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

// decodeBody reads a JSON request body into v.
func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return false
	}
	return true
}

// marketView is a market plus its current line, so a client does not have
// to price it from the quantities itself.
type marketView struct {
	*market.Market
	PriceYes float64 `json:"price_yes"`
	PriceNo  float64 `json:"price_no"`
}

func viewMarket(m *market.Market) marketView {
	yes, _ := m.Price(market.Yes)
	return marketView{Market: m, PriceYes: yes, PriceNo: 1 - yes}
}

func (s *server) listMarkets(w http.ResponseWriter, r *http.Request) {
	markets := s.store.List()
	views := make([]marketView, 0, len(markets))
	for _, m := range markets {
		views = append(views, viewMarket(m))
	}
	writeJSON(w, http.StatusOK, views)
}

type createMarketRequest struct {
	Question  string  `json:"question"`
	B         float64 `json:"b"`
	ExpiresAt string  `json:"expires_at,omitempty"`
}

func (s *server) createMarket(w http.ResponseWriter, r *http.Request) {
	var req createMarketRequest
	if !decodeBody(w, r, &req) {
		return
	}
	m, err := market.NewMarket("", req.Question, req.B)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.ExpiresAt != "" {
		exp, err := time.Parse(time.RFC3339, req.ExpiresAt)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		m.ExpiresAt = exp
	}
	s.store.Create(m)
	s.save()
	writeJSON(w, http.StatusCreated, viewMarket(m))
}

func (s *server) getMarket(w http.ResponseWriter, r *http.Request) {
	m, ok := s.store.Get(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, fmt.Errorf("market: unknown market %q", r.PathValue("id")))
		return
	}
	writeJSON(w, http.StatusOK, viewMarket(m))
}

type tradeRequest struct {
	UserID  string         `json:"user_id"`
	Outcome market.Outcome `json:"outcome"`
	Shares  float64        `json:"shares"`
}

func (s *server) buy(w http.ResponseWriter, r *http.Request) {
	var req tradeRequest
	if !decodeBody(w, r, &req) {
		return
	}
	order, err := s.ledger.PlaceBuy(req.UserID, r.PathValue("id"), req.Outcome, req.Shares)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.save()
	writeJSON(w, http.StatusCreated, order)
}

func (s *server) cashOut(w http.ResponseWriter, r *http.Request) {
	var req tradeRequest
	if !decodeBody(w, r, &req) {
		return
	}
	co, err := s.ledger.CashOut(req.UserID, r.PathValue("id"), req.Outcome, req.Shares)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.save()
	writeJSON(w, http.StatusCreated, co)
}

func (s *server) cashOutQuote(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	shares, err := strconv.ParseFloat(q.Get("shares"), 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	quote, err := s.ledger.QuoteCashOut(q.Get("user_id"), r.PathValue("id"), market.Outcome(q.Get("outcome")), shares)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, quote)
}

type settleRequest struct {
	Winner market.Outcome `json:"winner"`
}

func (s *server) settle(w http.ResponseWriter, r *http.Request) {
	var req settleRequest
	if !decodeBody(w, r, &req) {
		return
	}
	settlement, err := s.ledger.Settle(r.PathValue("id"), req.Winner)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.save()
	writeJSON(w, http.StatusOK, settlement)
}

type createUserRequest struct {
	UserID  string  `json:"user_id"`
	Balance float64 `json:"balance"`
}

func (s *server) createUser(w http.ResponseWriter, r *http.Request) {
	var req createUserRequest
	if !decodeBody(w, r, &req) {
		return
	}
	a, err := s.ledger.CreateAccount(req.UserID, req.Balance)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.save()
	writeJSON(w, http.StatusCreated, a)
}

// accountView is an account plus its exposure and limit, so a client can
// see how close the user is to their cap.
type accountView struct {
	*market.Account
	Exposure float64  `json:"exposure"`
	Limit    *float64 `json:"exposure_limit,omitempty"`
}

func (s *server) getUser(w http.ResponseWriter, r *http.Request) {
	a, ok := s.ledger.Account(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, fmt.Errorf("market: unknown user %q", r.PathValue("id")))
		return
	}
	exposure, _ := s.ledger.Exposure(a.UserID)
	view := accountView{Account: a, Exposure: exposure}
	if max, ok := s.ledger.ExposureLimit(a.UserID); ok {
		view.Limit = &max
	}
	writeJSON(w, http.StatusOK, view)
}

type depositRequest struct {
	Amount float64 `json:"amount"`
}

func (s *server) deposit(w http.ResponseWriter, r *http.Request) {
	var req depositRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if err := s.ledger.Deposit(r.PathValue("id"), req.Amount); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.save()
	a, _ := s.ledger.Account(r.PathValue("id"))
	writeJSON(w, http.StatusOK, a)
}

type limitRequest struct {
	Max float64 `json:"max"`
}

func (s *server) setLimit(w http.ResponseWriter, r *http.Request) {
	var req limitRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if err := s.ledger.SetExposureLimit(r.PathValue("id"), req.Max); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.save()
	writeJSON(w, http.StatusOK, map[string]any{"user_id": r.PathValue("id"), "exposure_limit": req.Max})
}

func (s *server) listPositions(w http.ResponseWriter, r *http.Request) {
	a, ok := s.ledger.Account(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, fmt.Errorf("market: unknown user %q", r.PathValue("id")))
		return
	}
	out := make([]market.Position, 0, len(a.Positions))
	for _, p := range a.Positions {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].MarketID < out[j].MarketID })
	writeJSON(w, http.StatusOK, out)
}

func (s *server) listOrders(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.ledger.Account(r.PathValue("id")); !ok {
		writeErr(w, http.StatusNotFound, fmt.Errorf("market: unknown user %q", r.PathValue("id")))
		return
	}
	writeJSON(w, http.StatusOK, s.ledger.Orders(r.PathValue("id")))
}

func (s *server) listCashOuts(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.ledger.Account(r.PathValue("id")); !ok {
		writeErr(w, http.StatusNotFound, fmt.Errorf("market: unknown user %q", r.PathValue("id")))
		return
	}
	writeJSON(w, http.StatusOK, s.ledger.CashOuts(r.PathValue("id")))
}
