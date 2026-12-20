package throttle

import (
	"context"
	"net/http"
	"sync"
	"time"
)

type Response struct {
	ID        int
	Status    int
	Attempts  int
	Duration  time.Duration
	StartedAt time.Time
	Err       error
}

func Do(ctx context.Context, client *http.Client, url string, n int, perSec int, retries int) []Response {
	if n < 0 {
		n = 0
	}
	if retries < 0 {
		retries = 0
	}
	if perSec < 1 {
		perSec = 1
	}

	workers := 5
	out := make([]Response, n)

	tick := time.NewTicker(time.Second / time.Duration(perSec))
	defer tick.Stop()

	jobs := make(chan int, n)
	for id := range n {
		jobs <- id
	}
	close(jobs)

	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for id := range jobs {
				out[id] = process(ctx, client, url, id, retries, tick)
			}
		})
	}
	wg.Wait()
	return out
}

func process(ctx context.Context, client *http.Client, url string, id int, retries int, tick *time.Ticker) Response {
	attempts := 0
	var status int
	var err error
	var start time.Time

loop:
	for att := 0; att <= retries; att++ {
		if ctx.Err() != nil {
			err = ctx.Err()
			status = 0
			break loop
		}
		select {
		case <-tick.C:
			if attempts == 0 {
				start = time.Now()
			}
			status, err = attempt(ctx, client, url)
			attempts++
			if err == nil && status < 500 {
				break loop
			}
		case <-ctx.Done():
			err = ctx.Err()
			status = 0
			break loop
		}

	}
	var duration time.Duration
	if !start.IsZero() {
		duration = time.Since(start)
	}

	return Response{ID: id, Status: status, Attempts: attempts, Duration: duration, StartedAt: start, Err: err}
}

func attempt(ctx context.Context, client *http.Client, url string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	resp, err := client.Do(req)
	status := 0
	if err == nil {
		status = resp.StatusCode
		resp.Body.Close()
	}
	return status, err
}
