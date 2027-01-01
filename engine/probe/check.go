package probe

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"slices"
	"strings"
	"sync"
	"time"
)

// Check is a test of a whole connection. Numbers are 0 until they are known.
type Check struct {
	Running bool     `json:"running"`
	Step    string   `json:"step,omitempty"`
	Country string   `json:"country,omitempty"`
	Ping    int64    `json:"ping"`   // ms, the middle of several
	Jitter  int64    `json:"jitter"` // ms between the fastest and the slowest
	Lost    int      `json:"lost"`   // of Tries
	Tries   int      `json:"tries"`
	Mbps    float64  `json:"mbps"`
	Sites   []Result `json:"sites,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// Replaced in tests.
var (
	pingURL = "https://www.cloudflare.com/cdn-cgi/trace"
	// The first often refuses addresses that many people share, as free servers have.
	speedURLs = []string{"https://speed.cloudflare.com/__down?bytes=10000000", "https://cachefly.cachefly.net/10mb.test"}
	openURLs  = [][2]string{{"Telegram", "https://t.me/"}, {"YouTube", "https://www.youtube.com/generate_204"},
		{"Instagram", "https://www.instagram.com/robots.txt"}, {"WhatsApp", "https://www.whatsapp.com/robots.txt"}, {"X", "https://x.com/robots.txt"}}
)

const pings = 6

// Run tests the connection that c uses. It loads at most 10 MB, for at most six
// seconds. tell gets every step.
func Run(ctx context.Context, c *http.Client, tell func(Check)) {
	r := Check{Running: true, Step: "Measuring the ping"}
	tell(r)
	end := func(msg string) {
		r.Running, r.Step, r.Error = false, "", msg
		if ctx.Err() == nil {
			tell(r)
		}
	}
	var took []int64
	for i := range pings + 1 {
		ms, body, err := ask(ctx, c, pingURL, 8*time.Second)
		if ctx.Err() != nil {
			return
		}
		if i == 0 { // only opens the connection
			if err != nil {
				end("Pages do not load over this connection.")
				return
			}
			for _, l := range strings.Split(body, "\n") {
				if v, ok := strings.CutPrefix(l, "loc="); ok {
					r.Country = strings.TrimSpace(v)
				}
			}
			continue
		}
		r.Tries++
		if err != nil {
			r.Lost++
		} else {
			took = append(took, ms)
			s := slices.Sorted(slices.Values(took))
			r.Ping, r.Jitter = s[len(s)/2], s[len(s)-1]-s[0]
		}
		tell(r)
	}

	r.Step = "Opening sites"
	tell(r)
	var wg sync.WaitGroup
	sites := make([]Result, len(openURLs))
	for i, u := range openURLs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			start := time.Now()
			_, _, err := ask(ctx, c, u[1], 12*time.Second)
			sites[i] = Result{Name: u[0], OK: err == nil, Took: time.Since(start).Milliseconds()}
			if err != nil {
				sites[i].Why = "does not open"
			}
		}()
	}
	wg.Wait()
	r.Sites, r.Step = sites, "Measuring the speed"
	if ctx.Err() != nil {
		return
	}
	tell(r)

	for _, u := range speedURLs {
		sctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		if req, err := http.NewRequestWithContext(sctx, http.MethodGet, u, nil); err == nil {
			if res, err := c.Do(req); err == nil {
				if res.StatusCode == http.StatusOK {
					r.Mbps = measure(res.Body, 6*time.Second, func(v float64) { r.Mbps = v; tell(r) })
				}
				res.Body.Close()
			}
		}
		cancel()
		if r.Mbps > 0 || ctx.Err() != nil {
			break
		}
	}
	end("")
}

// measure reads for at most limit and returns megabits per second. The first
// moments do not count, because every connection starts slowly.
func measure(b io.Reader, limit time.Duration, on func(float64)) float64 {
	buf := make([]byte, 64<<10)
	var n, skipped int64
	start := time.Now()
	from, last := start, start
	rate := func() float64 {
		d := time.Since(from).Seconds()
		if d <= 0 {
			return 0
		}
		return float64(n-skipped) * 8 / 1e6 / d
	}
	for time.Since(start) < limit {
		m, err := b.Read(buf)
		n += int64(m)
		if from == start && time.Since(start) > 700*time.Millisecond {
			from, skipped = time.Now(), n
		}
		if err != nil {
			break
		}
		if time.Since(last) > 250*time.Millisecond && n > skipped {
			last = time.Now()
			on(rate())
		}
	}
	if n-skipped < 200<<10 { // too little is left to judge by
		from, skipped = start, 0
	}
	return rate()
}

func ask(ctx context.Context, c *http.Client, url string, limit time.Duration) (ms int64, body string, err error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	start := time.Now()
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { start = time.Now() }})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	res, err := c.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer res.Body.Close()
	ms = max(1, time.Since(start).Milliseconds())
	b, err := io.ReadAll(io.LimitReader(res.Body, 256<<10))
	if err == nil && res.StatusCode >= 500 {
		err = errors.New(res.Status)
	}
	return ms, string(b), err
}
