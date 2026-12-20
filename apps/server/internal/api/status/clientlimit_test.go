package status

import (
	"net/http"
	"testing"
	"time"
)

func TestClientLimit(t *testing.T) {
	l := &clientLimit{window: time.Minute, max: 2, maxEntries: 2}
	now := time.Now()
	for i, want := range []bool{false, false, true} {
		if got := l.limited("a", now); got != want {
			t.Errorf("request %d: limited = %v, want %v", i+1, got, want)
		}
	}
	if l.limited("b", now) {
		t.Error("another client shares the first one's count")
	}
	if l.limited("a", now.Add(time.Minute)) {
		t.Error("still limited after the window")
	}
	// The map is full with a and b. A new client evicts only the oldest.
	l = &clientLimit{window: time.Minute, max: 1, maxEntries: 2}
	l.limited("a", now)
	l.limited("b", now.Add(time.Second))
	l.limited("c", now.Add(2*time.Second))
	if len(l.requests) != 2 || !l.limited("b", now.Add(3*time.Second)) {
		t.Errorf("filling the map reset b's count: %v", l.requests)
	}
}

func TestClientAddress(t *testing.T) {
	for _, c := range []struct {
		header http.Header
		peer   string
		want   string
	}{
		{http.Header{"X-Forwarded-For": {"1.1.1.1, 2.2.2.2"}}, "10.0.0.1:5000", "2.2.2.2"},
		{http.Header{"X-Forwarded-For": {"1.1.1.1", "3.3.3.3"}}, "10.0.0.1:5000", "3.3.3.3"},
		{http.Header{"X-Real-Ip": {"4.4.4.4"}}, "10.0.0.1:5000", "4.4.4.4"},
		{http.Header{}, "10.0.0.1:5000", "10.0.0.1"},
		{http.Header{}, "[::1]:5000", "::/64"},
		{http.Header{"X-Forwarded-For": {"2001:db8:1:2:aaaa::1"}}, "10.0.0.1:5000", "2001:db8:1:2::/64"},
		{http.Header{"X-Forwarded-For": {"::ffff:5.5.5.5"}}, "10.0.0.1:5000", "5.5.5.5"},
	} {
		if got := clientAddress(c.header, c.peer); got != c.want {
			t.Errorf("clientAddress(%v, %q) = %q, want %q", c.header, c.peer, got, c.want)
		}
	}
}
