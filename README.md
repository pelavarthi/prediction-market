# prediction-market

Kalshi-style prediction market in Go: binary event markets priced by an
LMSR market maker, live cash-out, live prices, and settlement.

A market asks a yes/no question ("Will it rain in Charlottesville on
Saturday?"). Each side has a price between 0 and 1 — the market's implied
probability. Buying YES at 62c pays $1 if the event happens. There is no
order book and no matching: a market maker sets the line, and the line
moves as money comes in.

## How the line is set

The market maker is a logarithmic market scoring rule (LMSR). It holds a
quantity of YES and NO shares outstanding, `q_yes` and `q_no`, and a
liquidity parameter `b`. The cost function is:

```
C(q) = b * ln(exp(q_yes / b) + exp(q_no / b))
```

The YES price is the softmax of the quantities:

```
p_yes = exp(q_yes / b) / (exp(q_yes / b) + exp(q_no / b))
```

Buying `x` YES shares costs `C(q + x) - C(q)`, so a big order pays a
worse average price than a small one: the line moves while the trade
fills. YES and NO always sum to $1, and the market maker's worst-case
loss is bounded at `b * ln(2)`. Small `b` means a twitchy line, large `b`
means a deep market.

A worked example, with `b = 100` and a fresh market at 50/50:

```
buy 20 YES   -> costs about $10.50, YES price moves to 55c
buy 10 NO    -> costs about $4.63,  YES price moves back to 52c
cash out 10 YES -> pays about $5.12, YES price falls back to 50c
settle YES   -> each YES share left pays $1, NO pays nothing
```

Every trade costs a 1% fee on the notional, charged on buys and
cash-outs alike.

## Quickstart

```sh
go run ./cmd/server
```

The server listens on `:8080` and seeds one example market ("Will it
rain in Charlottesville on Saturday?", `b = 100`). Its book is saved to
`data/book.json` after every change, so a restart picks up where the last
run left off.

```sh
curl localhost:8080/health          # {"status":"ok"}
curl localhost:8080/markets         # list markets with current prices
```

## Demo

`demo.sh` runs a scripted trading session against a fresh server: two
traders bet on the rain market, the line moves with their money, one
cashes out early, and the market settles. It builds both binaries, starts
the server on port 18080 with a throwaway snapshot, and cleans up after
itself.

```sh
./demo.sh
```

## CLI client

```sh
go run ./cmd/client markets
go run ./cmd/client signup -user alice -balance 1000
go run ./cmd/client buy -user alice -market mkt-1 -outcome YES -shares 20
go run ./cmd/client quote -user alice -market mkt-1 -outcome YES -shares 10
go run ./cmd/client cashout -user alice -market mkt-1 -outcome YES -shares 10
go run ./cmd/client positions -user alice
go run ./cmd/client prices -market mkt-1
go run ./cmd/client settle -market mkt-1 -winner YES
```

Use `-server http://localhost:18080` to point the client at another
server. Run it with no command to see the full list.

## API

Every endpoint answers JSON. Mutations save the book to disk.

| Method | Endpoint | What it does |
| ------ | -------- | ------------ |
| GET | `/health` | `{"status":"ok"}` |
| GET | `/markets` | List markets with current prices |
| POST | `/markets` | Create a market (`question`, `b`, optional `expires_at`) |
| GET | `/markets/{id}` | One market with its current prices |
| POST | `/markets/{id}/buy` | Buy shares (`user_id`, `outcome`, `shares`) |
| POST | `/markets/{id}/cashout` | Sell shares back to the market maker |
| GET | `/markets/{id}/cashout/quote` | Price a cash-out without placing it |
| GET | `/markets/{id}/prices` | Live prices as server-sent events |
| POST | `/markets/{id}/settle` | Resolve the market (`winner`) and pay out |
| POST | `/users` | Open an account (`user_id`, `balance`) |
| GET | `/users/{id}` | Account, exposure, and limit |
| POST | `/users/{id}/deposit` | Add funds |
| POST | `/users/{id}/limit` | Cap the user's exposure (`max`) |
| GET | `/users/{id}/positions` | Positions in every market |
| GET | `/users/{id}/orders` | Order history |
| GET | `/users/{id}/cashouts` | Cash-out history |

## Cash-out and settlement

A trader does not have to wait for settlement. Selling shares back to
the market maker pays `C(q) - C(q - x)` — the cost function run in
reverse — minus the same 1% fee as a buy, and the sale moves the line
back the other way. Partial cash-outs are allowed, and each position
tracks the average price its shares were bought at, so a cash-out
reports realized profit or loss against what was actually paid.

`GET /markets/{id}/prices` streams the market's line as server-sent
events: one JSON tick per line, starting with the current price, then a
tick after every trade. The stream ends when the market settles, and the
final tick carries the winner.

A market can carry an expiry time. Once it passes, no more buys or
cash-outs are allowed — the outcome is a fact waiting to be called, not
a bet — and settlement is what follows. Settling pays $1 per winning
share into each holder's balance and closes every position in the
market.

## Risk limits

A user can carry an exposure limit (`POST /users/{id}/limit`): the most
their open positions may be worth at current prices. A buy that would
push them over it is refused. The limit is part of the snapshot, so it
survives a restart.

## Layout

- `market/` — the market model, LMSR pricing, order flow, cash-out,
  settlement, live price feed, exposure limits, and snapshots
- `cmd/server/` — the HTTP server and REST API
- `cmd/client/` — the CLI demo client
- `demo.sh` — scripted demo session

## Test it

```sh
go test ./...
```

The test suite covers the LMSR invariants (prices in (0, 1), YES + NO =
1, bounded market-maker loss), order validation, fees, cash-out math,
settlement payouts, exposure limits, snapshot round-trips, and the API.
`cmd/server/demo_test.go` runs the full demo story over HTTP and checks
that every dollar reconciles: balance = start − buys + cash-out +
payout.
