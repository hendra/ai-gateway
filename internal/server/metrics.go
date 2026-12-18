package server

import (
	"fmt"
	"net/http"
	"sync/atomic"
)

type metrics struct {
	requestsTotal  atomic.Int64
	requestErrors  atomic.Int64
	streamRequests atomic.Int64
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	fmt.Fprintf(w, "# HELP ai_gateway_requests_total Total logical requests.\n")
	fmt.Fprintf(w, "# TYPE ai_gateway_requests_total counter\n")
	fmt.Fprintf(w, "ai_gateway_requests_total %d\n", s.metrics.requestsTotal.Load())
	fmt.Fprintf(w, "# HELP ai_gateway_request_errors_total Total request errors.\n")
	fmt.Fprintf(w, "# TYPE ai_gateway_request_errors_total counter\n")
	fmt.Fprintf(w, "ai_gateway_request_errors_total %d\n", s.metrics.requestErrors.Load())
	fmt.Fprintf(w, "# HELP ai_gateway_stream_requests_total Total streaming requests.\n")
	fmt.Fprintf(w, "# TYPE ai_gateway_stream_requests_total counter\n")
	fmt.Fprintf(w, "ai_gateway_stream_requests_total %d\n", s.metrics.streamRequests.Load())
}
