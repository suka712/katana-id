package agenttoken

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// VerifyHandler checks the bearer token in a request's Authorization header,
// the way a proxy's auth check would: forward the tool call's own header.
// The audience comes from the Katana-Audience header, the aud query
// parameter, or else defaultAudience.
//
// A good token gets 200 with its claims as JSON, plus Katana-User,
// Katana-Agent, Katana-Scope and Katana-Task headers for proxies to pass on.
// A bad one gets 401 with {"active":false,"error":code}.
//
// With WithAuthorizer, a good token must also be allowed the request: if
// not, 403 with {"active":false,"error":"denied","rule":...}; a request the
// authorizer can't read gets 400 invalid_request. "active" is true only on a
// 200, so a client that reads nothing else still refuses what it should.
func VerifyHandler(v *Verifier, defaultAudience string, opts ...HandlerOption) http.Handler {
	var o handlerOptions
	for _, opt := range opts {
		opt(&o)
	}
	stage := o.stage
	if stage == nil {
		stage = func(context.Context, string) func(string) { return func(string) {} }
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var start time.Time
		if o.record != nil {
			start = time.Now()
		}
		var cached bool
		record := func(r *http.Request, c *Claims, aud, code, rule string) {
			if o.record != nil {
				o.record(&Outcome{Request: r, Claims: c, Audience: aud, Code: code, Rule: rule, Cached: cached, Took: time.Since(start)})
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		token, ok := bearer(r.Header.Get("Authorization"))
		if !ok {
			refuse(w, "missing_token", "send the token as Authorization: Bearer <token>")
			record(r, nil, "", "missing_token", "")
			return
		}
		aud := r.Header.Get("Katana-Audience")
		if aud == "" {
			aud = r.URL.Query().Get("aud")
		}
		if aud == "" {
			aud = defaultAudience
		}
		if aud == "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"active":false,"error":"missing_audience"}`))
			record(r, nil, "", "missing_audience", "")
			return
		}
		done := stage(r.Context(), StageCheck)
		c, hit, err := v.verify(token, aud)
		cached = hit
		if err != nil {
			var e *Error
			if !errors.As(err, &e) {
				e = ErrMalformed
			}
			done(e.Code)
			refuse(w, e.Code, e.Message)
			record(r, nil, aud, e.Code, "")
			return
		}
		done("ok")
		h := w.Header()
		h.Set("Content-Type", "application/json")
		var rule string
		if o.authorize != nil {
			var allow bool
			var err error
			done := stage(r.Context(), StageDecide)
			allow, rule, err = o.authorize(r, &c)
			switch {
			case err != nil:
				done("invalid_request")
			case !allow:
				done("denied")
			default:
				done("ok")
			}
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				b := append([]byte(`{"active":false,"error":"invalid_request","error_description":`), appendString(nil, err.Error())...)
				w.Write(append(b, '}'))
				record(r, &c, aud, "invalid_request", "")
				return
			}
			if rule != "" {
				h.Set("Katana-Rule", rule)
			}
			if !allow {
				h.Set("WWW-Authenticate", `Bearer error="insufficient_scope", error_description="the policy does not allow this request"`)
				w.WriteHeader(http.StatusForbidden)
				b := append([]byte(`{"active":false,"error":"denied","rule":`), appendString(nil, rule)...)
				w.Write(append(b, '}'))
				record(r, &c, aud, "denied", rule)
				return
			}
		}
		h.Set("Katana-User", c.Subject)
		h.Set("Katana-Agent", c.Actor.Subject)
		h.Set("Katana-Scope", c.Scope)
		h.Set("Katana-Task", c.TaskID)
		w.Write(activeJSON(&c))
		record(r, &c, aud, "ok", rule)
	})
}

// A HandlerOption changes what VerifyHandler checks.
type HandlerOption func(*handlerOptions)

// An Authorizer decides whether a request with a good token may go ahead.
// rule names what decided, for the Katana-Rule header and the 403's body; it
// may be empty. An error means the request can't be decided as sent (400).
type Authorizer func(r *http.Request, c *Claims) (allow bool, rule string, err error)

type handlerOptions struct {
	authorize Authorizer
	record    func(*Outcome)
	stage     func(ctx context.Context, name string) (done func(code string))
}

// Outcome is how VerifyHandler answered one request, for WithRecorder.
type Outcome struct {
	Request  *http.Request
	Claims   *Claims // nil when the token was refused: its claims are unchecked
	Audience string
	// Code is "ok", or the error the client got: an Error code such as
	// "expired", or "missing_token", "missing_audience", "invalid_request",
	// "denied".
	Code   string
	Rule   string        // the policy rule that decided, if any
	Cached bool          // the token had been checked before, so its signature wasn't checked again
	Took   time.Duration // from the handler starting to its answer written
}

// The stages of answering a verify request, for WithStages.
const (
	StageCheck  = "check"  // the token: signature, times, audience, revocation
	StageDecide = "decide" // the request, by the authorizer
)

// WithStages calls begin as each stage of a request starts, and the func it
// returns when the stage ends, with "ok" or the error code. It is for
// tracing, and must not block.
func WithStages(begin func(ctx context.Context, stage string) (done func(code string))) HandlerOption {
	return func(o *handlerOptions) { o.stage = begin }
}

// WithRecorder calls record after every answer, for an audit log. It runs
// on the request path, so it must not block.
func WithRecorder(record func(*Outcome)) HandlerOption {
	return func(o *handlerOptions) { o.record = record }
}

// WithAuthorizer makes VerifyHandler ask authorize about every request whose
// token is good.
func WithAuthorizer(authorize Authorizer) HandlerOption {
	return func(o *handlerOptions) { o.authorize = authorize }
}

func bearer(h string) (string, bool) {
	const p = "Bearer "
	if len(h) <= len(p) || !strings.EqualFold(h[:len(p)], p) {
		return "", false
	}
	return h[len(p):], true
}

func refuse(w http.ResponseWriter, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token", error_description="`+msg+`"`)
	w.WriteHeader(http.StatusUnauthorized)
	w.Write([]byte(`{"active":false,"error":"` + code + `"}`))
}

// activeJSON is RFC 7662-shaped. Written by hand: it is on the hot path, and
// every value but the numbers goes through strconv.Quote-style escaping.
func activeJSON(c *Claims) []byte {
	b := make([]byte, 0, 384)
	b = append(b, `{"active":true,"sub":`...)
	b = appendString(b, c.Subject)
	b = append(b, `,"act":{"sub":`...)
	b = appendString(b, c.Actor.Subject)
	b = append(b, `},"aud":`...)
	b = appendString(b, c.Audience)
	b = append(b, `,"scope":`...)
	b = appendString(b, c.Scope)
	b = append(b, `,"task_id":`...)
	b = appendString(b, c.TaskID)
	b = append(b, `,"jti":`...)
	b = appendString(b, c.ID)
	b = append(b, `,"iat":`...)
	b = strconv.AppendInt(b, c.IssuedAt, 10)
	b = append(b, `,"exp":`...)
	b = strconv.AppendInt(b, c.ExpiresAt, 10)
	return append(b, '}')
}

func appendString(b []byte, s string) []byte {
	q, _ := json.Marshal(s) // escapes like encoding/json would
	return append(b, q...)
}

// JWKSHandler serves the keyring's public keys. Verifiers may cache them for
// five minutes; the keyring publishes the next key ahead of use, so that is safe.
func JWKSHandler(k *Keyring) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/jwk-set+json")
		w.Header().Set("Cache-Control", "public, max-age=300")
		w.Write(k.JWKS())
	})
}
