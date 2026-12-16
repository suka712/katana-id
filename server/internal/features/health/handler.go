package health

import (
	"net/http"
	"time"

	"gitlab.com/nauri/katana-id/server/internal/httputil"
)

type HealthResponse struct {
	Status string `json:"status"`
	Time   string `json:"time"`
}

func Health(w http.ResponseWriter, r *http.Request) {
	httputil.WriteJSON(w, 200, HealthResponse{
		Status: "ok",
		Time:   time.Now().Format(time.RFC3339),
	})
}
