package pool

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ilyutsik/pre-trainee-practice/internal/accesslog"
)

const (
	line200 = "203.1.113.10 GET /x 200 141\n"
	line404 = "203.0.113.11 GET /y 404 19\n"
)

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func checkPreWorker(t *testing.T, agg Aggregate, workers, jobs int) {
	t.Helper()
	sum := 0
	for id, count := range agg.PerWorker {
		if id < 1 || id > workers {
			t.Errorf("bad worker id %d", id)
		}
		sum += count
	}
	if sum != jobs {
		t.Errorf("sum(PreWorker) = %d, want = %d", sum, jobs)
	}
}

func TestRun_Example(t *testing.T) {
	dir := t.TempDir()
	jobs := []Job{
		{ID: 1, Path: writeFile(t, dir, "a.log", line200+line200)},
		{ID: 2, Path: writeFile(t, dir, "b.log", line404)},
		{ID: 3, Path: writeFile(t, dir, "c.log", "# only \n")},
		{ID: 3, Path: filepath.Join(dir, "missing.log")},
	}

	agg, res := Run(context.Background(), 2, jobs)

	want := Aggregate{Files: 4, Parsed: 3, Skipped: 1,
		ByStatus: map[int]int{200: 2, 404: 1},
		TopPaths: []accesslog.PathCount{{Path: "/x", Count: 2}, {Path: "/y", Count: 1}}}

	if !agg.equal(want) {
		t.Errorf("get = %+v, want = %+v", agg, want)
	}
	checkPreWorker(t, agg, 2, 4)
	if len(res) != 4 || res[3].Err == nil || res[3].Parsed != 0 {
		t.Errorf("bad results: %+v", res)
	}
}

func Test12Files(t *testing.T) {
	dir := t.TempDir()
	var jobs []Job
	for i := range 12 {
		content := line200 + line404
		if i == 5 {
			content = "# comment"
		}
		jobs = append(jobs, Job{ID: i, Path: writeFile(t, dir, fmt.Sprintf("f%02d.log", i), content)})
	}
	jobs = append(jobs, Job{ID: 13, Path: filepath.Join(dir, "missing.log")})

	agg, res := Run(context.Background(), 3, jobs)

	if agg.Files != 13 || agg.Parsed != 22 || len(res) != 13 {
		t.Errorf("got %+v", agg)
	}
	checkPreWorker(t, agg, 3, len(jobs))
}

func TestRunNilJobs(t *testing.T) {
	agg, res := Run(context.Background(), 3, nil)
	if agg.Parsed != 0 || len(res) != 0 {
		t.Errorf("got %+v, %+v", agg, res)
	}
}

func TestRun_MoreWorkersThenJobs(t *testing.T) {
	dir := t.TempDir()
	jobs := []Job{{ID: 0, Path: writeFile(t, dir, "job1.log", line200+line404)}}
	done := make(chan Aggregate, 1)
	go func() {
		agg, _ := Run(context.Background(), 3, jobs)
		done <- agg
	}()
	select {
	case agg := <-done:
		checkPreWorker(t, agg, 3, len(jobs))
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return, deadlock?")
	}
}

func TestRun_WorkersLessThenOne(t *testing.T) {
	dir := t.TempDir()
	jobs := []Job{{ID: 0, Path: writeFile(t, dir, "job1.log", line200+line404)}}
	agg, _ := Run(context.Background(), 0, jobs)
	checkPreWorker(t, agg, 1, len(jobs))
}

func TestRun_CanceledContext(t *testing.T) {
	dir := t.TempDir()
	var jobs []Job
	for i := range 12 {
		jobs = append(jobs, Job{ID: i, Path: writeFile(t, dir, fmt.Sprintf("f%02d.log", i), line200+line404)})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, res := Run(ctx, 3, jobs)

	if len(res) != 12 {
		t.Fatalf("len = %d", len(res))
	}
	for _, r := range res {
		if r.Err == nil && r.Parsed == 0 {
			t.Errorf("empty result without Err: %+v", r)
		}
	}
}
