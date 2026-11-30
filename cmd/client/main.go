// Command client is a small demo client for the prediction market server:
// list markets, sign up, buy, cash out, and watch live prices.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
)

func main() {
	server := flag.String("server", "http://localhost:8080", "market server address")
	flag.Parse()
	if flag.NArg() < 1 {
		usage()
		os.Exit(1)
	}
	c := &client{base: strings.TrimRight(*server, "/")}
	cmd, args := flag.Arg(0), flag.Args()[1:]
	if err := c.run(cmd, args); err != nil {
		fmt.Fprintln(os.Stderr, "client:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Println(`usage: client [-server URL] <command> [flags]

commands:
  markets                        list all markets
  market <id>                    show one market
  signup -user <id> -balance <n> open an account
  user <id>                      show an account, exposure, and limit
  deposit -user <id> -amount <n> add funds
  buy -user <id> -market <id> -outcome YES|NO -shares <n>
  cashout -user <id> -market <id> -outcome YES|NO -shares <n>
  quote -user <id> -market <id> -outcome YES|NO -shares <n>
  positions -user <id>           show a user's positions
  orders -user <id>              show a user's orders
  limit -user <id> -max <n>      cap a user's exposure
  settle -market <id> -winner YES|NO
  prices -market <id>            stream live prices`)
}

type client struct{ base string }

func (c *client) run(cmd string, args []string) error {
	switch cmd {
	case "markets":
		return c.listMarkets()
	case "market":
		if len(args) != 1 {
			return fmt.Errorf("market needs one id")
		}
		return c.get("/markets/" + args[0])
	case "user":
		if len(args) != 1 {
			return fmt.Errorf("user needs one id")
		}
		return c.get("/users/" + args[0])
	case "signup":
		fs := flag.NewFlagSet("signup", flag.ContinueOnError)
		user := fs.String("user", "", "user id")
		balance := fs.Float64("balance", 0, "opening balance")
		if err := fs.Parse(args); err != nil {
			return err
		}
		return c.post("/users", map[string]any{"user_id": *user, "balance": *balance})
	case "deposit":
		fs := flag.NewFlagSet("deposit", flag.ContinueOnError)
		user := fs.String("user", "", "user id")
		amount := fs.Float64("amount", 0, "amount to add")
		if err := fs.Parse(args); err != nil {
			return err
		}
		return c.post("/users/"+*user+"/deposit", map[string]any{"amount": *amount})
	case "buy":
		return c.trade("buy", args)
	case "cashout":
		return c.trade("cashout", args)
	case "quote":
		fs := flag.NewFlagSet("quote", flag.ContinueOnError)
		user := fs.String("user", "", "user id")
		marketID := fs.String("market", "", "market id")
		outcome := fs.String("outcome", "YES", "YES or NO")
		shares := fs.Float64("shares", 0, "shares")
		if err := fs.Parse(args); err != nil {
			return err
		}
		q := url.Values{"user_id": {*user}, "outcome": {*outcome}, "shares": {fmt.Sprint(*shares)}}
		return c.get("/markets/" + *marketID + "/cashout/quote?" + q.Encode())
	case "positions":
		fs := flag.NewFlagSet("positions", flag.ContinueOnError)
		user := fs.String("user", "", "user id")
		if err := fs.Parse(args); err != nil {
			return err
		}
		return c.get("/users/" + *user + "/positions")
	case "orders":
		fs := flag.NewFlagSet("orders", flag.ContinueOnError)
		user := fs.String("user", "", "user id")
		if err := fs.Parse(args); err != nil {
			return err
		}
		return c.get("/users/" + *user + "/orders")
	case "limit":
		fs := flag.NewFlagSet("limit", flag.ContinueOnError)
		user := fs.String("user", "", "user id")
		max := fs.Float64("max", 0, "exposure cap")
		if err := fs.Parse(args); err != nil {
			return err
		}
		return c.post("/users/"+*user+"/limit", map[string]any{"max": *max})
	case "settle":
		fs := flag.NewFlagSet("settle", flag.ContinueOnError)
		marketID := fs.String("market", "", "market id")
		winner := fs.String("winner", "", "YES or NO")
		if err := fs.Parse(args); err != nil {
			return err
		}
		return c.post("/markets/"+*marketID+"/settle", map[string]any{"winner": *winner})
	case "prices":
		fs := flag.NewFlagSet("prices", flag.ContinueOnError)
		marketID := fs.String("market", "", "market id")
		if err := fs.Parse(args); err != nil {
			return err
		}
		return c.streamPrices(*marketID)
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}

// trade runs a buy or a cash-out: same flags, different endpoint.
func (c *client) trade(kind string, args []string) error {
	fs := flag.NewFlagSet(kind, flag.ContinueOnError)
	user := fs.String("user", "", "user id")
	marketID := fs.String("market", "", "market id")
	outcome := fs.String("outcome", "YES", "YES or NO")
	shares := fs.Float64("shares", 0, "shares")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return c.post("/markets/"+*marketID+"/"+kind,
		map[string]any{"user_id": *user, "outcome": *outcome, "shares": *shares})
}

func (c *client) listMarkets() error {
	resp, err := http.Get(c.base + "/markets")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		return err
	}
	var markets []struct {
		ID       string  `json:"id"`
		Question string  `json:"question"`
		PriceYes float64 `json:"price_yes"`
		PriceNo  float64 `json:"price_no"`
		Open     bool    `json:"open"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&markets); err != nil {
		return err
	}
	for _, m := range markets {
		status := "open"
		if !m.Open {
			status = "closed"
		}
		fmt.Printf("%s  YES %.2f / NO %.2f  %s  [%s]\n", m.ID, m.PriceYes, m.PriceNo, m.Question, status)
	}
	return nil
}

// get fetches a JSON endpoint and pretty-prints it.
func (c *client) get(path string) error {
	resp, err := http.Get(c.base + path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		return err
	}
	return printJSON(resp.Body)
}

// post sends a JSON body and pretty-prints the response.
func (c *client) post(path string, body map[string]any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	resp, err := http.Post(c.base+path, "application/json", bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		return err
	}
	return printJSON(resp.Body)
}

// streamPrices prints each live price tick until the server closes the
// stream or the user stops the client.
func (c *client) streamPrices(marketID string) error {
	resp, err := http.Get(c.base + "/markets/" + marketID + "/prices")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		return err
	}
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var tick struct {
			PriceYes float64 `json:"price_yes"`
			PriceNo  float64 `json:"price_no"`
			QYes     float64 `json:"q_yes"`
			QNo      float64 `json:"q_no"`
			Resolved bool    `json:"resolved"`
			Winner   string  `json:"winner"`
		}
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &tick); err != nil {
			return err
		}
		fmt.Printf("YES %.3f / NO %.3f  (q: %.0f / %.0f)", tick.PriceYes, tick.PriceNo, tick.QYes, tick.QNo)
		if tick.Resolved {
			fmt.Printf("  settled: %s wins", tick.Winner)
		}
		fmt.Println()
	}
	return scanner.Err()
}

func checkStatus(resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	var body struct {
		Error string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || body.Error == "" {
		return fmt.Errorf("server returned %s", resp.Status)
	}
	return fmt.Errorf("server returned %s: %s", resp.Status, body.Error)
}

func printJSON(r io.Reader) error {
	var v any
	if err := json.NewDecoder(r).Decode(&v); err != nil {
		return err
	}
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	return nil
}
