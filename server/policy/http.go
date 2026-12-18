package policy

import (
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"

	"gitlab.com/nauri/katana-id/server/agenttoken"
)

// MaxResourceHeader caps the Katana-Resource header, in bytes.
const MaxResourceHeader = 8 << 10

// Live holds the policy in force, so it can be swapped while requests run.
type Live struct{ p atomic.Pointer[Policy] }

// NewLive starts with p in force.
func NewLive(p *Policy) *Live {
	l := &Live{}
	l.p.Store(p)
	return l
}

// Set puts p in force for every decision from now on.
func (l *Live) Set(p *Policy) { l.p.Store(p) }

// Get returns the policy in force.
func (l *Live) Get() *Policy { return l.p.Load() }

// Authorizer decides requests for agenttoken.VerifyHandler. The tool names
// the action in a Katana-Action header and may describe the resource as a
// JSON object in a Katana-Resource header; the token supplies the rest (see
// Input).
func (l *Live) Authorizer() agenttoken.Authorizer {
	return func(r *http.Request, c *agenttoken.Claims) (bool, string, error) {
		action := r.Header.Get("Katana-Action")
		if action == "" {
			return false, "", errors.New("send the action as Katana-Action: <action>, e.g. events.create")
		}
		var resource map[string]any
		if raw := r.Header.Get("Katana-Resource"); raw != "" {
			if len(raw) > MaxResourceHeader {
				return false, "", errors.New("Katana-Resource is over 8 KiB")
			}
			if err := json.Unmarshal([]byte(raw), &resource); err != nil || resource == nil {
				return false, "", errors.New(`Katana-Resource must be a JSON object, e.g. {"owner":"u_123"}`)
			}
		}
		d := l.Get().Decide(Input(c, action, resource))
		return d.Allow, d.Rule, nil
	}
}
