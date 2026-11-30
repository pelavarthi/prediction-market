#!/bin/sh
# demo: a scripted trading session against a fresh prediction market server.
# Two traders bet on the seeded rain market, the line moves with their
# money, one cashes out early, and the market settles. Run from the repo
# root: ./demo.sh — it builds both binaries, starts the server on port
# 18080 with a throwaway snapshot, and cleans up after itself.
set -eu
cd "$(dirname "$0")"

tmp=$(mktemp -d)
server_pid=
trap 'kill "$server_pid" 2>/dev/null || true; rm -rf "$tmp"' EXIT INT TERM

go build -o "$tmp/server" ./cmd/server
go build -o "$tmp/client" ./cmd/client

"$tmp/server" -addr :18080 -data "$tmp/book.json" >"$tmp/server.log" 2>&1 &
server_pid=$!

for i in $(seq 1 20); do
	if curl -fsS http://localhost:18080/health >/dev/null 2>&1; then
		break
	fi
	sleep 0.25
done

client="$tmp/client -server http://localhost:18080"
market=mkt-1

say() { printf '\n### %s\n' "$1"; }

say "The market opens at 50/50 — a fresh market prices each side at half."
$client markets

say "Alice and Bob each sign up with \$1000."
$client signup -user alice -balance 1000
$client signup -user bob -balance 1000

say "Alice buys 20 YES: she thinks it will rain. The line moves her way."
$client buy -user alice -market "$market" -outcome YES -shares 20
$client market "$market"

say "Bob buys 10 NO: he disagrees, and the line moves back toward 50/50."
$client buy -user bob -market "$market" -outcome NO -shares 10
$client market "$market"

say "Live prices: watch the line tick while Alice buys 5 more YES."
$client prices -market "$market" &
prices_pid=$!
sleep 1
$client buy -user alice -market "$market" -outcome YES -shares 5 >/dev/null
sleep 3
kill "$prices_pid" 2>/dev/null || true
wait "$prices_pid" 2>/dev/null || true

say "Alice cashes out half her YES early instead of waiting for settlement."
$client quote -user alice -market "$market" -outcome YES -shares 10
$client cashout -user alice -market "$market" -outcome YES -shares 10

say "It rains. The market settles YES, and each remaining YES share pays \$1."
$client settle -market "$market" -winner YES

say "Final balances: Alice kept her cash-out plus her payout, Bob's NO is worth nothing."
$client user alice
$client user bob

say "Done — the book was saved to a snapshot along the way, so a restart would pick up here."
