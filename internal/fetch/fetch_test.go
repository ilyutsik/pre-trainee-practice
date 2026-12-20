package fetch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func server(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(20 * time.Millisecond)
		b := []byte("<title>Hello</title>")
		w.Write(b)
	})
	mux.HandleFunc("/ok/empty", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(20 * time.Millisecond)
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(120 * time.Millisecond)
		b := []byte("<title>Slow</title>")
		w.Write(b)
	})
	mux.HandleFunc("/err", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	mux.HandleFunc("/gone", func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			return
		}
		conn, _, err := hj.Hijack()
		if err != nil {
			return
		}
		conn.Close()
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestOrderUrls(t *testing.T) {
	srv := server(t)
	cases := []struct {
		name      string
		url       string
		status    int
		title     string
		wantedErr bool
	}{
		{"ok", srv.URL + "/ok", 200, "Hello", false},
		{"empty title ok", srv.URL + "/ok/empty", 200, "", false},
		{"slow", srv.URL + "/slow", 200, "Slow", false},
		{"err", srv.URL + "/err", 500, "", false},
		{"gone", srv.URL + "/gone", 0, "", true},
	}

	var u []string
	for _, c := range cases {
		u = append(u, c.url)
	}
	res := Fetch(context.Background(), nil, u, 2)
	for i, c := range cases {
		if len(res) != len(cases) {
			t.Fatalf("len(res)=%d; want=%v", len(res), len(cases))
		}
		t.Run(c.name, func(t *testing.T) {
			if !(res[i].URL == c.url && res[i].Status == c.status && res[i].Title == c.title && (res[i].Err != nil) == c.wantedErr) {
				t.Errorf("got url=%v, status=%v, title=%v, err=%v; want url=%v, status=%v, title=%v, wantedErr=%v", res[i].URL, res[i].Status, res[i].Title, res[i].Err, c.url, c.status, c.title, c.wantedErr)
			}
		})
	}
}

func TestFetch_cap(t *testing.T) {
	var cur, maxSeen atomic.Int32

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := cur.Add(1)
		defer cur.Add(-1)

		for {
			old := maxSeen.Load()

			if n <= old {
				break
			}

			if maxSeen.CompareAndSwap(old, n) {
				break
			}
		}

		time.Sleep(20 * time.Millisecond)
	})

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	url := make([]string, 10)
	for i := range 10 {
		url[i] = srv.URL
	}
	limit := 3

	client := &http.Client{Timeout: 5 * time.Second}
	res := Fetch(context.Background(), client, url, limit)

	for i := range res {
		if url[i] != res[i].URL || res[i].Status != 200 {
			t.Errorf("got url=%v status=%v, err=%v; want url=%v satus=200", res[i].URL, res[i].Status, res[i].Err, url[i])
		}
	}

	if got := maxSeen.Load(); got != int32(limit) {
		t.Errorf("got=%v; limit=%v", got, limit)
	}
}

func TestTimeDelay(t *testing.T) {
	delay := 50 * time.Millisecond
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(delay)
	})

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	url := make([]string, 8)
	for i := range 8 {
		url[i] = srv.URL
	}

	client := &http.Client{Timeout: 5 * time.Second}
	start := time.Now()
	res := Fetch(context.Background(), client, url, 1)
	dur1 := time.Since(start)
	for i := range res {
		if res[i].Err != nil {
			t.Fatalf("url=%v err=%v", res[i].URL, res[i].Err)
		}
	}
	start = time.Now()
	res = Fetch(context.Background(), client, url, 8)
	for i := range res {
		if res[i].Err != nil {
			t.Fatalf("url=%v err=%v", res[i].URL, res[i].Err)
		}
	}
	dur8 := time.Since(start)
	if !(dur1 >= delay*8 && dur8 < delay*2) {
		t.Errorf("got dur1=%v dur8=%v; want dur1~%v dur8~%v", dur1, dur8, delay*8, delay*2)
	}
}

func TestNilSliceOfUrls(t *testing.T) {
	var url []string
	client := &http.Client{Timeout: 5 * time.Second}
	res := Fetch(context.Background(), client, url, 1)
	if len(res) != 0 {
		t.Fatalf("len res of nil url slice is not 0; len=%v", len(res))
	}
}

func TestCanceledContext(t *testing.T) {
	srv := server(t)
	urls := []string{srv.URL + "/ok", srv.URL + "/ok/empty", srv.URL + "/slow", srv.URL + "/err", srv.URL + "/gone"}
	client := &http.Client{Timeout: 5 * time.Second}
	cth, cancel := context.WithCancel(context.Background())
	cancel()
	res := Fetch(cth, client, urls, 1)
	if len(res) != len(urls) {
		t.Fatalf("len(res)=%d; want=%v", len(res), len(urls))
	}
	for i := range res {
		if res[i].Err == nil {
			t.Errorf("result %d: expected error, got nil", i)
			continue
		}
		if !errors.Is(res[i].Err, context.Canceled) {
			t.Errorf("result %d: expected context canceled error, got %v", i, res[i].Err)
		}
		if res[i].Status != 0 {
			t.Errorf("result %d: status=%d, want=0", i, res[i].Status)
		}
	}
}

func TestDouble(t *testing.T) {
	srv := server(t)
	urls := []string{srv.URL + "/ok", srv.URL + "/ok/empty", srv.URL + "/ok", srv.URL + "/ok", srv.URL + "/ok/empty"}
	client := &http.Client{Timeout: 5 * time.Second}
	res := Fetch(context.Background(), client, urls, 3)

	for i := range res {
		if res[i].Err != nil {
			t.Errorf("result %d: expected status 200 got error=%v ", i, res[i].Err)
			continue
		}
		if urls[i] != res[i].URL {
			t.Errorf("got=%v want=%v", res[i].URL, urls[i])
		}
	}
}

func TestLimit(t *testing.T) {
	srv := server(t)
	urls := []string{srv.URL + "/ok", srv.URL + "/ok/empty", srv.URL + "/ok", srv.URL + "/ok", srv.URL + "/ok/empty"}
	client := &http.Client{Timeout: 5 * time.Second}
	res := Fetch(context.Background(), client, urls, 0)

	if len(res) != len(urls) {
		t.Fatalf("len(res)=%d, want %d", len(res), len(urls))
	}
	for i, r := range res {
		if r.Err != nil {
			t.Errorf("result %d: unexpected error=%v ", i, res[i].Err)
			continue
		}
		if r.Status != http.StatusOK {
			t.Errorf("result %d: status=%v want=200", i, r.Status)
		}
		if r.URL != urls[i] {
			t.Errorf("result %d: url=%v, want=%v", i, r.URL, urls[i])
		}
	}
}

func TestBadUrl(t *testing.T) {
	urls := []string{"/NotOk"}
	client := &http.Client{Timeout: 5 * time.Second}
	res := Fetch(context.Background(), client, urls, 1)

	if len(res) != len(urls) {
		t.Fatalf("len(res)=%d, want %d", len(res), len(urls))
	}
	for i, r := range res {
		if r.URL != urls[i] {
			t.Errorf("result %d (%q): url=%v, want=%v", i, urls[i], r.URL, urls[i])
		}
		if r.Err == nil {
			t.Errorf("result %d (%q): expected error; got nil ", i, urls[i])
		}
		if r.Status != 0 {
			t.Errorf("result %d (%q): status=%d want=200", i, urls[i], r.Status)
		}
	}
}
