package normalize

import (
	"encoding/json"
	"net/http"
)

// Problem is an RFC 9457 error body. Clients should branch on Code.
type Problem struct {
	Type      string `json:"type"`
	Title     string `json:"title"`
	Status    int    `json:"status"`
	Detail    string `json:"detail,omitempty"`
	Code      string `json:"code"`
	RequestID string `json:"request_id,omitempty"`
}

func problem(status int, code, detail string) *Problem {
	return &Problem{Type: "about:blank", Title: http.StatusText(status), Status: status, Code: code, Detail: detail}
}

func invalid(detail string) *Problem {
	return problem(http.StatusBadRequest, "invalid_request", detail)
}

func (p *Problem) write(w http.ResponseWriter, requestID string) {
	p.RequestID = requestID
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(p.Status)
	json.NewEncoder(w).Encode(p)
}
