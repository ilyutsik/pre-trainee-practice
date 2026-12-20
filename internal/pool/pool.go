package pool

import (
	"context"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ilyutsik/pre-trainee-practice/internal/accesslog"
)

type Job struct {
	ID   int
	Path string
}

type task struct {
	idx int
	job Job
}

type FileResult struct {
	JobID   int
	Path    string
	Parsed  int
	Skipped int
	Err     error
	Elapsed time.Duration
}

type Aggregate struct {
	Files     int
	Parsed    int
	Skipped   int
	ByStatus  map[int]int
	TopPaths  []accesslog.PathCount // top 5, same tie-break as Stage 2
	PerWorker map[int]int           // worker id -> jobs completed
}

func (aggregate1 *Aggregate) equal(aggregate2 Aggregate) bool {
	return aggregate1.Parsed == aggregate2.Parsed &&
		aggregate1.Skipped == aggregate2.Skipped &&
		aggregate1.Files == aggregate2.Files &&
		maps.Equal(aggregate1.ByStatus, aggregate2.ByStatus) &&
		slices.Equal(aggregate1.TopPaths, aggregate2.TopPaths)
}

type local struct {
	parsed, skipped, done int
	byStatus              map[int]int
	paths                 map[string]int
}

func Run(ctx context.Context, workers int, jobs []Job) (Aggregate, []FileResult) {
	if workers < 1 {
		workers = 1
	}
	wg := sync.WaitGroup{}

	results := make([]FileResult, len(jobs))
	locals := make([]local, workers)
	ch := make(chan task)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			l := &locals[id]
			l.byStatus = map[int]int{}
			l.paths = map[string]int{}
			for t := range ch {
				if ctx.Err() != nil {
					results[t.idx] = FileResult{JobID: t.job.ID, Path: t.job.Path, Err: ctx.Err()}
					continue
				}
				results[t.idx] = parse(t.job, l)
				l.done++
			}
		}(w)
	}

send:
	for i, j := range jobs {
		select {
		case ch <- task{i, j}:
		case <-ctx.Done():
			break send
		}
	}
	close(ch)
	wg.Wait()

	for i := range results {
		if results[i].Path == "" {
			results[i] = FileResult{Path: jobs[i].Path, JobID: jobs[i].ID, Err: ctx.Err()}
		}
	}

	paths := make(map[string]int)
	aggregate := Aggregate{Files: len(jobs), ByStatus: make(map[int]int), PerWorker: make(map[int]int)}
	for idx, l := range locals {
		for status, count := range l.byStatus {
			aggregate.ByStatus[status] += count
		}
		for p, n := range l.paths {
			paths[p] += n
		}
		aggregate.PerWorker[idx+1] = l.done
		aggregate.Parsed += l.parsed
		aggregate.Skipped += l.skipped
	}

	top := make([]accesslog.PathCount, 0, len(paths))
	for p, n := range paths {
		top = append(top, accesslog.PathCount{Path: p, Count: n})
	}
	sort.Slice(top, func(i, j int) bool {
		if top[i].Count != top[j].Count {
			return top[i].Count > top[j].Count
		}
		return top[i].Path < top[j].Path
	})
	if len(top) > 5 {
		top = top[0:5]
	}
	aggregate.TopPaths = top
	return aggregate, results
}

func parse(job Job, l *local) FileResult {
	start := time.Now()
	data, err := os.ReadFile(job.Path)
	res := FileResult{Path: job.Path, JobID: job.ID}
	if err != nil {
		res.Err = err
		res.Elapsed = time.Since(start)
		return res
	}
	text := string(data)

	sum := accesslog.Summarize(text, 5)
	res.Parsed = sum.Parsed
	res.Skipped = sum.Skipped

	lines := strings.SplitSeq(text, "\n")
	for line := range lines {
		lineInfo, ok := accesslog.ParseLine(line)
		if !ok {
			continue
		}
		l.paths[lineInfo.Path]++
		l.byStatus[lineInfo.Status]++
	}
	l.parsed += res.Parsed
	l.skipped += res.Skipped
	res.Elapsed = time.Since(start)
	return res
}
