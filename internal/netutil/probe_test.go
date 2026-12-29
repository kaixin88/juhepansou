package netutil

import (
	"testing"
	"time"
)

func TestIsPublicHostRejectsNonPublicAddresses(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "::1", "10.1.2.3", "172.16.0.1", "192.168.1.1",
		"169.254.169.254", "fe80::1", "100.64.0.1", "0.0.0.0", "", "not-a-host",
	}
	for _, h := range blocked {
		if IsPublicHost(h) {
			t.Fatalf("expected %q to be rejected", h)
		}
	}
	allowed := []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"}
	for _, h := range allowed {
		if !IsPublicHost(h) {
			t.Fatalf("expected %q to be accepted", h)
		}
	}
}

func TestProbeClientRefusesPrivateDial(t *testing.T) {
	c := NewProbeClient("", 3*time.Second)
	_, err := c.Get("http://127.0.0.1:9/")
	if err == nil {
		t.Fatalf("expected loopback request to be refused")
	}
}
