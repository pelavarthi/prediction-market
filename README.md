# prediction-market

Kalshi-style prediction market in Go: binary event markets priced by an
LMSR market maker, live cash-out, live prices, and settlement.

A market asks a yes/no question ("Will it rain in Charlottesville on
Saturday?"). Each side has a price between 0 and 1, the market's implied
probability. Buying YES at 62c pays $1 if the event happens. The line is set
by a logarithmic market scoring rule (LMSR) market maker: it holds a quantity
of YES and NO shares outstanding and a liquidity parameter `b`, and the price
moves smoothly as money comes in. YES and NO always sum to $1, and the market
maker's worst-case loss is bounded at `b * ln(2)`.

## Layout

- `market/` — the market model, LMSR pricing, and the in-memory store
- `cmd/server/` — the HTTP server

## Run it

```sh
go run ./cmd/server
```

Then `curl localhost:8080/health` should return `{"status":"ok"}`.

## Pricing

The line is set by the market maker, not by matching buyers and sellers.
Buying shares costs `C(q + x) - C(q)`, where `C` is the LMSR cost function,
so a big order pays a worse average price than a small one: the line moves
while the trade fills. `Market.QuoteBuy` / `QuoteSell` price a trade without
moving the market; `Buy` / `Sell` apply it. `ImpactCurve` shows how the
price bends as a buy fills, and `LossIf` / `MaxLoss` show the market
maker's exposure: its worst-case loss is always at most `b * ln(2)`. Small
`b` means a twitchy line, large `b` means a deep market.

## Cash-out

A trader does not have to wait for settlement. `Ledger.CashOut` sells
shares back to the market maker at the current price: the proceeds are
`C(q) - C(q - x)`, minus the same 1% fee as a buy, and the sale moves the
line back the other way. Partial cash-outs are allowed, and each position
tracks the average price its shares were bought at, so a cash-out reports
realized profit or loss against what was actually paid. `QuoteCashOut`
prices a cash-out without moving anything.

## Live prices and settlement

`GET /markets/{id}/prices` streams the market's line as server-sent
events: one JSON tick per line, starting with the current price, then a
tick after every trade. The stream ends when the market settles, and the
final tick carries the winner. Underneath, `PriceFeed` is a small pub/sub
hub: each trade publishes a tick, and a slow watcher just misses a tick
instead of holding up the market.

A market can carry an expiry time (`Market.ExpiresAt`); once it passes,
no more buys or cash-outs are allowed, and the market waits for
settlement. `Ledger.Settle` resolves a market on YES or NO and pays $1
per winning share into each holder's balance, closing out every position.

## Test it

```sh
go test ./...
```
