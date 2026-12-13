package tsversion

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCheck(t *testing.T) {
	body := `{"Version":"1.106.5","TarballsVersion":"1.106.5","MSIsVersion":"1.106.4","MacZipsVersion":"1.106.5","Tarballs":{}}`
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "hs-panel" {
			t.Errorf("user agent %q", r.Header.Get("User-Agent"))
		}
		if fail {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	at := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	c := &Checker{URL: srv.URL, Now: func() time.Time { return at }}
	if err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := c.Latest()
	if s.Source != "url" || s.Latest.Version.String() != "1.106.5" || s.Latest.For("Windows").String() != "1.106.4" || !s.CheckedAt.Equal(at) {
		t.Fatalf("state: %+v %+v", s, s.Latest)
	}
	// A failed check keeps the last good answer and reports the error.
	fail = true
	if err := c.Check(context.Background()); err == nil {
		t.Fatal("no error")
	}
	if s := c.Latest(); s.Latest == nil || s.Error == "" {
		t.Fatalf("after failure: %+v", s)
	}
}

func TestPinnedMakesNoRequest(t *testing.T) {
	c := &Checker{URL: "http://127.0.0.1:1/never", Pinned: "1.94.2"}
	c.Run(context.Background()) // returns at once when pinned
	if s := c.Latest(); s.Source != "pinned" || s.Latest.Version.String() != "1.94.2" {
		t.Fatalf("pinned: %+v", s)
	}
	off := &Checker{}
	off.Run(context.Background())
	if s := off.Latest(); s.Latest != nil {
		t.Fatalf("disabled: %+v", s)
	}
}
