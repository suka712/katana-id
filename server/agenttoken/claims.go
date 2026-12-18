package agenttoken

import "strings"

// Claims are the contents of an agent token.
type Claims struct {
	Issuer    string `json:"iss"`
	Subject   string `json:"sub"` // the user the agent acts for
	Audience  string `json:"aud"` // the one tool that accepts the token
	ClientID  string `json:"client_id"`
	Scope     string `json:"scope"` // space-separated
	TaskID    string `json:"task_id"`
	Actor     Actor  `json:"act"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
	ID        string `json:"jti"`
	// GrantID is the grant the token came from, so revoking the grant can
	// refuse its tokens. Empty for tokens made without one.
	GrantID string `json:"grant_id,omitempty"`
}

// Actor is the party acting for the subject: the agent.
type Actor struct {
	Subject string `json:"sub"`
}

// HasScope reports whether the token carries scope s.
func (c *Claims) HasScope(s string) bool {
	for f := range strings.FieldsSeq(c.Scope) {
		if f == s {
			return true
		}
	}
	return false
}
