package agenttoken

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

// VerifyHandler checks the bearer token in a request's Authorization header,
// the way a proxy's auth check would: forward the tool call's own header.
// The audience comes from the Katana-Audience header, the aud query
// parameter, or else defaultAudience.
//
// A good token gets 200 with its claims as JSON, plus Katana-User,
// Katana-Agent, Katana-Scope and Katana-Task headers for proxies to pass on.
// A bad one gets 401 with {"active":false,"error":code}.
func VerifyHandler(v *Verifier, defaultAudience string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		token, ok := bearer(r.Header.Get("Authorization"))
		if !ok {
			refuse(w, "missing_token", "send the token as Authorization: Bearer <token>")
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
			return
		}
		c, err := v.Verify(token, aud)
		if err != nil {
			var e *Error
			if !errors.As(err, &e) {
				e = ErrMalformed
			}
			refuse(w, e.Code, e.Message)
			return
		}
		h := w.Header()
		h.Set("Content-Type", "application/json")
		h.Set("Katana-User", c.Subject)
		h.Set("Katana-Agent", c.Actor.Subject)
		h.Set("Katana-Scope", c.Scope)
		h.Set("Katana-Task", c.TaskID)
		w.Write(activeJSON(&c))
	})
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
