package location

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestResolveByIP_RejectsZeroCoords(t *testing.T) {
	prev := ipgeoDo
	ipgeoDo = func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"loc":"0,0","city":"","region":"","country":""}`)),
			Header:     make(http.Header),
		}, nil
	}
	t.Cleanup(func() { ipgeoDo = prev })

	if _, err := resolveByIP(context.Background(), nopCache{}); err == nil {
		t.Fatal("expected error for (0,0) ipgeo response")
	}
}
