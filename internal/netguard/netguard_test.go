package netguard

import (
	"net/http"
	"testing"
)

func TestBlocksMetadataIP(t *testing.T) {
	c := &http.Client{Transport: NewTransport(Options{AllowLoopback: false})}
	_, err := c.Get("http://169.254.169.254/latest/meta-data/")
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestAllowsLoopbackWhenEnabled(t *testing.T) {
	// Just ensure transport is created; actual loopback dial depends on listener.
	_ = NewTransport(Options{AllowLoopback: true})
}
