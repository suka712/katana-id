package main

import (
	"math/rand/v2"
	"strconv"
)

var (
	agents    = []string{"assistant", "scheduler-7", "mailer-2", "cleanup-bot", "mailer-untrusted", "scraper-1"}
	domains   = []string{"example.com", "example.org", "elsewhere.net"}
	allScopes = []string{"events:read", "events:write", "board:write", "mail:read", "mail:send",
		"files:read", "files:write", "secrets:read", "payments:read", "payments:send"}
)

// inputs makes n requests like the four tools would send, from a fixed seed:
// mostly well formed, some for other users' things, a few with attributes
// missing or of the wrong type.
func inputs(n int, seed uint64) []map[string]any {
	r := rand.New(rand.NewPCG(seed, 1))
	pick := func(xs []string) string { return xs[r.IntN(len(xs))] }
	chance := func(p float64) bool { return r.Float64() < p }
	out := make([]map[string]any, n)
	for i := range out {
		user := "u" + strconv.Itoa(r.IntN(50))
		owner := user
		if chance(0.15) {
			owner = "u" + strconv.Itoa(r.IntN(50))
		}
		var scopes []any
		for _, s := range allScopes {
			if chance(0.75) {
				scopes = append(scopes, s)
			}
		}
		res := map[string]any{}
		var action string
		switch r.IntN(4) {
		case 0:
			action = pick([]string{"events.read", "events.create", "events.update", "events.delete"})
			res["owner"] = owner
			res["duration"] = float64(15 * 60 * (1 + r.IntN(24)))
			res["calendar"] = pick([]string{"personal", "team", "board"})
			res["attendees"] = float64(r.IntN(80))
			res["created_by"] = pick(agents)
			if chance(0.3) {
				res["shared_with"] = []any{"u" + strconv.Itoa(r.IntN(50)), user}
			}
		case 1:
			action = pick([]string{"mail.read", "mail.send"})
			res["mailbox"], res["from"] = owner, owner
			res["recipient_domain"] = pick(domains)
			res["recipients"] = float64(1 + r.IntN(30))
			res["reply"] = chance(0.4)
			res["attachments"] = float64(r.IntN(3))
		case 2:
			action = pick([]string{"files:read", "files:write", "files:share", "files:delete"})
			res["owner"] = owner
			res["visibility"] = pick([]string{"private", "org"})
			res["size"] = float64(r.IntN(200 << 20))
			res["share_domain"] = pick(domains)
			res["trashed"] = chance(0.5)
			res["classification"] = pick([]string{"public", "internal", "secret"})
		default:
			action = pick([]string{"payments.quote", "payments.send"})
			res["payer"] = owner
			res["amount"] = float64(r.IntN(1500))
			res["currency"] = pick([]string{"USD", "EUR", "VND", "GBP"})
			res["new_payee"] = chance(0.3)
		}
		res["locked"] = chance(0.03)
		// A few malformed requests: an attribute missing, or a string where a number goes.
		if chance(0.05) {
			for k := range res {
				delete(res, k)
				break
			}
		}
		if chance(0.03) {
			for k, v := range res {
				if _, ok := v.(float64); ok {
					res[k] = "12"
					break
				}
			}
		}
		out[i] = map[string]any{
			"action": action, "user": user, "agent": pick(agents), "task": "t" + strconv.Itoa(i),
			"scopes": scopes, "resource": res,
		}
	}
	return out
}
