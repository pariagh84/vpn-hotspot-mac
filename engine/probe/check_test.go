package probe

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRun(t *testing.T) {
	block := make([]byte, 50<<10)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ping":
			time.Sleep(3 * time.Millisecond)
			_, _ = w.Write([]byte("x=1\nloc=NL\n"))
		case "/speed": // 50 KB each 25 ms are 16 Mbit/s
			for range 50 {
				if _, err := w.Write(block); err != nil {
					return
				}
				w.(http.Flusher).Flush()
				time.Sleep(25 * time.Millisecond)
			}
		case "/bad":
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer s.Close()
	pingURL, speedURLs = s.URL+"/ping", []string{s.URL + "/bad", s.URL + "/speed"} // the first one refuses
	openURLs = [][2]string{{"Good", s.URL + "/good"}, {"Bad", s.URL + "/bad"}}
	var last Check
	Run(t.Context(), http.DefaultClient, func(c Check) { last = c })
	if last.Running || last.Error != "" || last.Country != "NL" || last.Ping < 3 || last.Tries != pings || last.Lost != 0 || len(last.Sites) != 2 || !last.Sites[0].OK || last.Sites[1].OK {
		t.Errorf("%+v", last)
	}
	if last.Mbps < 8 || last.Mbps > 20 {
		t.Errorf("%.1f Mbit/s", last.Mbps)
	}
	s.Close()
	Run(t.Context(), http.DefaultClient, func(c Check) { last = c })
	if last.Running || last.Error == "" {
		t.Errorf("%+v", last)
	}
}
