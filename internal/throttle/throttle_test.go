package throttle

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sort"
	"sync"
	"testing"
	"time"
)

func fixedServer(code int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(code)
	}))
}

func TestAlways200(t *testing.T) {
	srv := fixedServer(200)
	defer srv.Close()

	start := time.Now()
	res := Do(context.Background(), srv.Client(), srv.URL, 8, 4, 0)
	elapsed := time.Since(start)

	if len(res) != 8 {
		t.Fatalf("len = %d, want 8", len(res))
	}
	for i, r := range res {
		if r.ID != i || r.Err != nil || r.Attempts != 1 || r.Status != 200 {
			t.Errorf("res[%d] = %+v", i, r)
		}
	}
	if elapsed < 1500*time.Millisecond {
		t.Errorf("too fast: %v, limit doesnt work", elapsed)
	}
}

func TestRetryAfter500(t *testing.T) {
	var mu sync.Mutex
	calls := map[string]int{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls[r.URL.RawQuery]++
		n := calls[r.URL.RawQuery]
		mu.Unlock()

		if r.URL.Query().Get("fail") == "1" && n == 1 {
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()

	res := Do(context.Background(), srv.Client(), srv.URL+"/?fail=1", 1, 10, 2)

	if res[0].Attempts != 2 || res[0].Status != 200 || res[0].Err != nil {
		t.Errorf("got %+v, want Attempts=2 Status=200", res[0])
	}
}

func TestAlways500(t *testing.T) {
	srv := fixedServer(500)
	defer srv.Close()

	res := Do(context.Background(), srv.Client(), srv.URL, 1, 10, 5)

	if res[0].Status != 500 || res[0].Attempts != 6 || res[0].Err != nil {
		t.Errorf("got = %+v, want Attempts=6 Status=500", res[0])
	}
}

func TestNoRetryOn404(t *testing.T) {
	srv := fixedServer(404)
	defer srv.Close()

	res := Do(context.Background(), srv.Client(), srv.URL, 1, 10, 3)

	if res[0].Status != 404 || res[0].Attempts != 1 || res[0].Err != nil {
		t.Errorf("got = %+v, want = Attempts=1 Status=404", res[0])
	}
}

func TestEmptyN(t *testing.T) {
	srv := fixedServer(200)
	defer srv.Close()

	for _, n := range []int{0, -1} {
		res := Do(context.Background(), srv.Client(), srv.URL, n, 10, 0)
		if len(res) != 0 {
			t.Errorf("n=%d: len = %d, want 0", n, len(res))
		}
	}
}

func TestContextTimeout(t *testing.T) {
	numBefore := runtime.NumGoroutine()
	srv := fixedServer(200)

	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()

	res := Do(ctx, srv.Client(), srv.URL, 20, 2, 0)
	srv.Close()

	time.Sleep(100 * time.Millisecond)
	if numAfter := runtime.NumGoroutine(); numAfter > numBefore {
		t.Errorf("goroutine leak: before=%d, after=%d", numBefore, numAfter)
	}

	if len(res) != 20 {
		t.Fatalf("len = %d, want 20", len(res))
	}

	failed := 0
	success := 0
	for i, r := range res {
		switch {
		case r.Err == nil:
			success++
		case errors.Is(r.Err, context.DeadlineExceeded):
			failed++
		default:
			t.Errorf("res[%d] = %+v, not success, not ctx err", i, r)
		}
	}

	if failed == 0 {
		t.Errorf("context errors were expected")
	}
}

func TestRateLimit(t *testing.T) {
	const (
		n      = 15
		perSec = 15
	)

	var mu sync.Mutex
	var stamps []time.Time

	srv := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		now := time.Now()
		mu.Lock()
		stamps = append(stamps, now)
		mu.Unlock()
		writer.WriteHeader(200)
	}))
	defer srv.Close()

	Do(context.Background(), srv.Client(), srv.URL, n, perSec, 0)

	mu.Lock()
	defer mu.Unlock()

	if len(stamps) != n {
		t.Fatalf("server see %d requests, want %d", len(stamps), n)
	}

	sort.Slice(stamps, func(i, j int) bool {
		return stamps[i].Before(stamps[j])
	})

	for i := range stamps {
		limit := stamps[i].Add(time.Second)
		count := 0

		for j := i; j < len(stamps) && stamps[j].Before(limit); j++ {
			count++
		}

		if count > perSec {
			t.Errorf("in window [t[%d], +1s]) %d requests, limit %d", i, count, perSec)
		}
	}
}
