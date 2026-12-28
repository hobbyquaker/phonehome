package localdns

import (
	"context"
	"errors"
	"maps"
	"net"
	"testing"
)

func TestNames(t *testing.T) {
	lookup := func(_ context.Context, addr string) ([]string, error) {
		switch addr {
		case "10.0.2.5":
			return []string{"tv.example.org.", "bedroom.example.org."}, nil
		case "10.0.2.6":
			return nil, &net.DNSError{IsNotFound: true}
		case "10.0.2.7":
			return nil, errors.New("no answer")
		}
		t.Error("asked for", addr)
		return nil, nil
	}
	got, err := Names(context.Background(), lookup, map[string]string{"a": "10.0.2.5", "b": "10.0.2.6", "c": "10.0.2.7", "d": "198.18.0.1", "e": "", "f": "2001:db8::1"})
	if err == nil || !maps.Equal(got, map[string]string{"a": "bedroom.example.org", "b": ""}) {
		t.Error(got, err)
	}
}
