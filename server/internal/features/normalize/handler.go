package normalize

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata" // zones must resolve even in images without tzdata
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"gitlab.com/nauri/katana-id/server/internal/httputil"
	"gitlab.com/nauri/katana-id/server/internal/limits"
)

const (
	maxInputRunes  = 2000
	maxBatchItems  = 100
	maxSingleBytes = 64 << 10
	maxBatchBytes  = 3 << 20
)

var countryRegex = regexp.MustCompile(`^[A-Z]{2}$`)

// ErrUnknownKey is returned by Config.LookupKey for keys that don't exist or were revoked.
var ErrUnknownKey = errors.New("unknown API key")

// Key is an accepted API key.
type Key struct {
	ID         string
	AccountID  string
	DailyLimit int
}

type Config struct {
	Normalizers []Normalizer
	// SessionEmail returns the signed-in user's email, or false for anonymous callers.
	SessionEmail func(*http.Request) (string, bool)
	// LookupKey checks an API key. Errors other than ErrUnknownKey are internal.
	LookupKey func(ctx context.Context, key string) (Key, error)
	// TrustedProxies is how many proxies in front of the server append to X-Forwarded-For.
	TrustedProxies int
	// Limits counts inputs. nil: in memory, for this handler alone.
	Limits *limits.Limiter
}

type Handler struct {
	byID         map[string]Normalizer
	descriptors  []Descriptor
	sessionEmail func(*http.Request) (string, bool)
	lookupKey    func(context.Context, string) (Key, error)
	limits       *limits.Limiter
	proxies      int
	now          func() time.Time
}

func invalid(detail string) *httputil.Problem {
	return httputil.NewProblem(http.StatusBadRequest, "invalid_request", detail)
}

func NewHandler(cfg Config) *Handler {
	h := &Handler{
		byID:         map[string]Normalizer{},
		descriptors:  []Descriptor{},
		sessionEmail: cfg.SessionEmail,
		lookupKey:    cfg.LookupKey,
		limits:       cfg.Limits,
		proxies:      cfg.TrustedProxies,
		now:          time.Now,
	}
	if h.limits == nil {
		h.limits = limits.New(nil)
	}
	for _, n := range cfg.Normalizers {
		d := n.Descriptor()
		h.byID[d.ID] = n
		h.descriptors = append(h.descriptors, d)
	}
	return h
}

// Routes mounts the API. Call it on the /v1 router.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/normalizers", h.List)
	r.Get("/normalizers/{id}", h.Get)
	r.Post("/normalize/{id}", h.Normalize)
	r.Post("/normalize/{id}/batch", h.Batch)
}

type contextBody struct {
	ReferenceTime *string  `json:"reference_time"`
	Timezone      *string  `json:"timezone"`
	Locales       []string `json:"locales"`
	Country       *string  `json:"country"`
}

type singleBody struct {
	Input   *string         `json:"input"`
	Context contextBody     `json:"context"`
	Options json.RawMessage `json:"options"`
}

type batchBody struct {
	Items []struct {
		ID    *string `json:"id"`
		Input *string `json:"input"`
	} `json:"items"`
	Context contextBody     `json:"context"`
	Options json.RawMessage `json:"options"`
}

type meta struct {
	Engine    string  `json:"engine"`
	Cached    bool    `json:"cached"`
	LatencyMS float64 `json:"latency_ms"`
	RequestID string  `json:"request_id"`
}

type response struct {
	ID           *string       `json:"id,omitempty"` // batch only
	Normalizer   string        `json:"normalizer"`
	Version      string        `json:"version"`
	Status       Status        `json:"status"`
	Result       any           `json:"result"`
	Confidence   float64       `json:"confidence"`
	Alternatives []Alternative `json:"alternatives"`
	Spans        []Span        `json:"spans"`
	Warnings     []string      `json:"warnings"`
	Meta         meta          `json:"meta"`
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"normalizers": h.descriptors})
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	n, p := h.lookup(r)
	if p != nil {
		p.Write(w, httputil.RequestID(r))
		return
	}
	httputil.WriteJSON(w, http.StatusOK, n.Descriptor())
}

func (h *Handler) Normalize(w http.ResponseWriter, r *http.Request) {
	id := httputil.RequestID(r)
	res, p := h.single(w, r, id)
	if p != nil {
		p.Write(w, id)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) single(w http.ResponseWriter, r *http.Request, requestID string) (*response, *httputil.Problem) {
	n, who, p := h.open(r)
	if p != nil {
		return nil, p
	}
	var body singleBody
	if p := decode(w, r, maxSingleBytes, &body); p != nil {
		return nil, p
	}
	if p := checkInput(body.Input); p != nil {
		return nil, p
	}
	c, p := h.resolveContext(body.Context)
	if p != nil {
		return nil, p
	}
	// Counted after validation, so malformed requests don't use up free tries.
	if h.exceeded(w, r, who, 1) {
		return nil, limited(who)
	}
	return run(r.Context(), n, Request{Input: *body.Input, Context: c, Options: body.Options}, requestID)
}

func (h *Handler) Batch(w http.ResponseWriter, r *http.Request) {
	id := httputil.RequestID(r)
	res, p := h.batch(w, r, id)
	if p != nil {
		p.Write(w, id)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"results": res})
}

func (h *Handler) batch(w http.ResponseWriter, r *http.Request, requestID string) ([]*response, *httputil.Problem) {
	n, who, p := h.open(r)
	if p != nil {
		return nil, p
	}
	var body batchBody
	if p := decode(w, r, maxBatchBytes, &body); p != nil {
		return nil, p
	}
	if len(body.Items) == 0 || len(body.Items) > maxBatchItems {
		return nil, invalid(fmt.Sprintf("items must hold 1 to %d entries.", maxBatchItems))
	}
	for i, item := range body.Items {
		if p := checkInput(item.Input); p != nil {
			p.Detail = fmt.Sprintf("items[%d]: %s", i, p.Detail)
			return nil, p
		}
	}
	c, p := h.resolveContext(body.Context)
	if p != nil {
		return nil, p
	}
	if h.exceeded(w, r, who, len(body.Items)) {
		return nil, limited(who)
	}
	results := make([]*response, len(body.Items))
	for i, item := range body.Items {
		res, p := run(r.Context(), n, Request{Input: *item.Input, Context: c, Options: body.Options}, requestID)
		if p != nil {
			return nil, p
		}
		res.ID = item.ID
		results[i] = res
	}
	return results, nil
}

// open finds the normalizer and identifies the caller.
func (h *Handler) open(r *http.Request) (Normalizer, caller, *httputil.Problem) {
	n, p := h.lookup(r)
	if p != nil {
		return nil, caller{}, p
	}
	// A bad key is an error even for a signed-in user: falling back to another
	// identity would hide the mistake until that identity's limit ran out.
	if header := r.Header.Get("Authorization"); header != "" {
		scheme, token, _ := strings.Cut(header, " ")
		if !strings.EqualFold(scheme, "Bearer") || h.lookupKey == nil {
			return nil, caller{}, unauthorized()
		}
		key, err := h.lookupKey(r.Context(), strings.TrimSpace(token))
		if errors.Is(err, ErrUnknownKey) {
			return nil, caller{}, unauthorized()
		}
		if err != nil {
			slog.ErrorContext(r.Context(), "API key lookup", "err", err)
			return nil, caller{}, httputil.NewProblem(http.StatusInternalServerError, "internal", "Something went wrong.")
		}
		return n, caller{key: &key}, nil
	}
	if h.sessionEmail != nil {
		if email, ok := h.sessionEmail(r); ok {
			return n, caller{email: email}, nil
		}
	}
	return n, caller{}, nil
}

func unauthorized() *httputil.Problem {
	return httputil.NewProblem(http.StatusUnauthorized, "unauthorized", "Unknown or revoked API key.")
}

func (h *Handler) lookup(r *http.Request) (Normalizer, *httputil.Problem) {
	n, ok := h.byID[chi.URLParam(r, "id")]
	if !ok {
		return nil, httputil.NewProblem(http.StatusNotFound, "unknown_normalizer", "No normalizer has this id. See GET /v1/normalizers.")
	}
	return n, nil
}

func limited(who caller) *httputil.Problem {
	if who == (caller{}) {
		return httputil.NewProblem(http.StatusTooManyRequests, "rate_limited", "That's all the free tries for today. Sign in to keep going.")
	}
	return httputil.NewProblem(http.StatusTooManyRequests, "rate_limited", "Daily limit reached.")
}

func run(ctx context.Context, n Normalizer, req Request, requestID string) (*response, *httputil.Problem) {
	start := time.Now()
	out, err := n.Normalize(ctx, req)
	elapsed := time.Since(start)
	if err != nil {
		var bad *OptionsError
		if errors.As(err, &bad) {
			return nil, invalid(bad.Detail)
		}
		slog.ErrorContext(ctx, "normalize", "normalizer", n.Descriptor().ID, "err", err)
		return nil, httputil.NewProblem(http.StatusInternalServerError, "internal", "Something went wrong.")
	}
	d := n.Descriptor()
	res := &response{
		Normalizer:   d.ID,
		Version:      d.Version,
		Status:       out.Status,
		Result:       out.Result,
		Confidence:   out.Confidence,
		Alternatives: out.Alternatives,
		Spans:        out.Spans,
		Warnings:     out.Warnings,
		Meta: meta{
			Engine:    "rules",
			LatencyMS: math.Round(float64(elapsed.Nanoseconds())/1e3) / 1e3,
			RequestID: requestID,
		},
	}
	// Arrays are always present, never null.
	if res.Alternatives == nil {
		res.Alternatives = []Alternative{}
	}
	if res.Spans == nil {
		res.Spans = []Span{}
	}
	if res.Warnings == nil {
		res.Warnings = []string{}
	}
	return res, nil
}

func decode(w http.ResponseWriter, r *http.Request, limit int64, into any) *httputil.Problem {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	err := dec.Decode(into)
	if err == nil {
		if _, extra := dec.Token(); extra != io.EOF {
			err = errors.New("trailing data")
		}
	}
	var tooBig *http.MaxBytesError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &tooBig):
		return httputil.NewProblem(http.StatusRequestEntityTooLarge, "input_too_long", "Request body is too large.")
	default:
		return invalid("Request body is not valid JSON for this endpoint.")
	}
}

func checkInput(input *string) *httputil.Problem {
	if input == nil || strings.TrimSpace(*input) == "" {
		return invalid("input is required.")
	}
	if utf8.RuneCountInString(*input) > maxInputRunes {
		return httputil.NewProblem(http.StatusRequestEntityTooLarge, "input_too_long", fmt.Sprintf("input is longer than %d characters.", maxInputRunes))
	}
	return nil
}

func (h *Handler) resolveContext(b contextBody) (Context, *httputil.Problem) {
	c := Context{Reference: h.now(), Location: time.UTC, Locales: b.Locales}
	if b.Timezone != nil {
		// LoadLocation also accepts "" and "Local", which would leak the server's zone.
		loc, err := time.LoadLocation(*b.Timezone)
		if err != nil || *b.Timezone == "" || *b.Timezone == "Local" {
			return c, invalid("context.timezone must be an IANA zone such as Asia/Ho_Chi_Minh.")
		}
		c.Location = loc
	}
	if b.ReferenceTime != nil {
		t, err := time.Parse(time.RFC3339, *b.ReferenceTime)
		if err != nil {
			return c, invalid("context.reference_time must be an RFC 3339 date-time with an offset.")
		}
		c.Reference = t
	}
	for _, l := range b.Locales {
		if l != "vi" && l != "en" {
			return c, invalid("context.locales may only contain vi and en.")
		}
	}
	if b.Country != nil {
		if !countryRegex.MatchString(*b.Country) {
			return c, invalid("context.country must be a two-letter ISO 3166 code.")
		}
		c.Country = *b.Country
	}
	c.Reference = c.Reference.In(c.Location)
	return c, nil
}
