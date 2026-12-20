package fetch

import (
	"context"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Result struct {
	URL      string
	Status   int    // 0 if no response
	Title    string // first <title>...</title>, trimmed, optional empty
	Duration time.Duration
	Err      error
}

type Stats struct {
	Total      int
	OK         int
	Failed     int
	Average    time.Duration // of successful requests only; 0 if none
	FastestURL string
	SlowestURL string
}

var re = regexp.MustCompile("(?is)<title>(.*?)</title>")

func Fetch(ctx context.Context, client *http.Client, urls []string, limit int) []Result {
	wg := sync.WaitGroup{}
	out := make([]Result, len(urls))
	if limit < 1 {
		limit = 1
	}
	if client == nil {
		client = http.DefaultClient
	}
	ch := make(chan int, limit)
	for i := range urls {
		ch <- 1
		wg.Add(1)
		go request(ctx, client, &wg, out, i, ch, urls[i])
	}
	wg.Wait()
	return out
}

func request(ctx context.Context, client *http.Client, wg *sync.WaitGroup, out []Result, i int, ch <-chan int, url string) {
	defer wg.Done()
	defer func() {
		<-ch
	}()
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		out[i] = Result{URL: url, Err: err}
		return
	}
	resp, err := client.Do(req)
	if err != nil {
		out[i] = Result{URL: url, Err: err}
		return
	}
	defer resp.Body.Close()
	status := resp.StatusCode
	var title string
	var duration time.Duration
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		title = ""
	} else {
		m := re.FindStringSubmatch(string(body))
		if m != nil {
			title = strings.TrimSpace(m[1])
		}
	}
	duration = time.Since(start)
	out[i] = Result{URL: url, Status: status, Title: title, Duration: duration, Err: err}

}

func Summarize(results []Result) Stats {
	sum := time.Millisecond * 0
	ok := 0
	failed := 0
	maximum := time.Millisecond * 0
	minimum := time.Millisecond * time.Duration(3600000)
	fastUrl := ""
	slowUrl := ""
	for _, r := range results {
		if r.Status >= 200 && r.Status <= 299 {
			ok++
			sum += r.Duration
			if r.Duration < minimum {
				minimum = r.Duration
				fastUrl = r.URL
			}
			if r.Duration > maximum {
				maximum = r.Duration
				slowUrl = r.URL
			}
			continue
		}
		if r.Err != nil {
			failed++
		}
	}
	avg := sum / (time.Millisecond * time.Duration(ok))
	return Stats{Total: len(results), OK: ok, Failed: failed, Average: avg, FastestURL: fastUrl, SlowestURL: slowUrl}
}
