//nolint:testpackage // This test needs unexported hooks to avoid running a browser.
package webrunner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gosom/google-maps-scraper/gmaps"
	"github.com/gosom/google-maps-scraper/runner"
	"github.com/gosom/google-maps-scraper/runner/resume"
	"github.com/gosom/google-maps-scraper/web"
	"github.com/gosom/scrapemate"
)

func TestScrapeJobMarksOKBeforeClosingMate(t *testing.T) {
	t.Parallel()

	repo := &memoryJobRepo{}
	svc := web.NewService(repo, t.TempDir())
	job := web.Job{
		ID:     "job-1",
		Name:   "coffee",
		Date:   time.Now().UTC(),
		Status: web.StatusPending,
		Data: web.JobData{
			Keywords: []string{"coffee"},
			Lang:     "en",
			Zoom:     15,
			Lat:      "37.7749",
			Lon:      "-122.4194",
			FastMode: true,
			Radius:   1000,
			Depth:    10,
			MaxTime:  time.Minute,
		},
	}

	if err := svc.Create(context.Background(), &job); err != nil {
		t.Fatalf("create job: %v", err)
	}

	w := &webrunner{
		svc: svc,
		cfg: &runner.Config{DataFolder: t.TempDir(), Concurrency: 1},
		setupMate: func(_ context.Context, _ *os.File, _ *web.Job, _ *resume.IdentitySet, _ bool) (mateRunner, error) {
			return fakeMate{
				onClose: func() {
					got, err := svc.Get(context.Background(), job.ID)
					if err != nil {
						t.Fatalf("get job during close: %v", err)
					}

					if got.Status != web.StatusOK {
						t.Fatalf("status during close = %q, want %q", got.Status, web.StatusOK)
					}
				},
			}, nil
		},
	}

	if err := w.scrapeJob(context.Background(), &job); err != nil {
		t.Fatalf("scrape job: %v", err)
	}
}

func TestScrapeJobStopDoesNotMarkFinished(t *testing.T) {
	t.Parallel()

	repo := &memoryJobRepo{}
	svc := web.NewService(repo, t.TempDir())
	job := web.Job{
		ID:     "job-stop",
		Name:   "dentistas",
		Date:   time.Now().UTC(),
		Status: web.StatusPending,
		Data: web.JobData{
			Keywords: []string{"dentista"},
			Lang:     "pt",
			Depth:    1,
			MaxTime:  time.Minute,
		},
	}

	if err := svc.Create(context.Background(), &job); err != nil {
		t.Fatalf("create job: %v", err)
	}

	started := make(chan struct{})
	w := &webrunner{
		svc: svc,
		cfg: &runner.Config{DataFolder: t.TempDir(), Concurrency: 1},
		setupMate: func(context.Context, *os.File, *web.Job, *resume.IdentitySet, bool) (mateRunner, error) {
			return fakeMate{start: func(ctx context.Context, _ ...scrapemate.IJob) error {
				close(started)
				<-ctx.Done()

				return ctx.Err()
			}}, nil
		},
	}

	done := make(chan error, 1)
	go func() {
		done <- w.scrapeJob(context.Background(), &job)
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("scrape did not start")
	}

	current, err := svc.Get(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("get job: %v", err)
	}

	current.Status = web.StatusStopped
	if err := svc.Update(context.Background(), &current); err != nil {
		t.Fatalf("stop job: %v", err)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("scrape job: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("scrape did not stop")
	}

	got, err := svc.Get(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("get job: %v", err)
	}

	if got.Status != web.StatusStopped {
		t.Fatalf("status = %q, want stopped", got.Status)
	}
}

func TestScrapeJobWriterDoesNotTreatQueuedPlaceAsSaved(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	repo := &memoryJobRepo{}
	svc := web.NewService(repo, dir)
	job := web.Job{
		ID: "job-writer-copy", Name: "Colegio", Date: time.Now().UTC(), Status: web.StatusPending,
		Data: web.JobData{
			Keywords: []string{"colegio"},
			Lang:     "pt",
			Zoom:     14,
			Lat:      "-16.68",
			Lon:      "-49.27",
			Radius:   5000,
			Depth:    1,
			MaxTime:  time.Minute,
		},
	}
	if err := svc.Create(context.Background(), &job); err != nil {
		t.Fatal(err)
	}

	const link = "https://www.google.com/maps/place/Colegio/data=!4m7"
	w := &webrunner{
		svc: svc,
		cfg: &runner.Config{DataFolder: dir, Concurrency: 1},
		setupMate: func(_ context.Context, _ *os.File, _ *web.Job, ids *resume.IdentitySet, _ bool) (mateRunner, error) {
			return fakeMate{start: func(ctx context.Context, seeds ...scrapemate.IJob) error {
				if len(seeds) != 1 {
					t.Fatalf("seeds = %d", len(seeds))
				}
				gjob, ok := seeds[0].(*gmaps.GmapJob)
				if !ok || gjob.Deduper == nil {
					t.Fatal("seed is not a map job with a deduper")
				}
				if !gjob.Deduper.AddIfNotExists(ctx, link) {
					t.Fatal("deduper rejected a new place")
				}
				if ids.Has(link) {
					t.Fatal("queued place was marked as already saved")
				}
				return nil
			}}, nil
		},
	}

	if err := w.scrapeJob(context.Background(), &job); err != nil {
		t.Fatalf("scrape job: %v", err)
	}
}

func TestScrapeJobResumeAppendsAndKeepsTheOldRow(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	const id = "job-resume"
	path := filepath.Join(dir, id+".csv")
	original := "link,title\nhttps://maps.example/a,Clinica A\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	repo := &memoryJobRepo{}
	svc := web.NewService(repo, dir)
	job := web.Job{
		ID: id, Name: "Hospital", Date: time.Now().UTC(), Status: web.StatusPending,
		Data: web.JobData{Keywords: []string{"Hospital"}, Lang: "pt", Zoom: 15, Lat: "-16.6", Lon: "-49.2", Radius: 5000, Depth: 1, MaxTime: time.Minute},
	}
	if err := svc.Create(context.Background(), &job); err != nil {
		t.Fatal(err)
	}

	w := &webrunner{
		svc: svc,
		cfg: &runner.Config{DataFolder: dir, Concurrency: 1},
		setupMate: func(_ context.Context, file *os.File, _ *web.Job, ids *resume.IdentitySet, writeHeader bool) (mateRunner, error) {
			if writeHeader {
				t.Fatal("existing csv must be appended")
			}
			if ids == nil || !ids.Has("https://maps.example/a") {
				t.Fatal("existing link was not loaded")
			}
			if _, err := file.WriteString("https://maps.example/b,Clinica B\n"); err != nil {
				t.Fatal(err)
			}
			return fakeMate{}, nil
		},
	}

	if err := w.scrapeJob(context.Background(), &job); err != nil {
		t.Fatalf("scrape job: %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(got), "https://maps.example/a") || !strings.Contains(string(got), "https://maps.example/b") {
		t.Fatalf("csv = %q", got)
	}
}

func TestScrapeJobBrowserFailureMarksFailed(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	repo := &memoryJobRepo{}
	svc := web.NewService(repo, dir)
	job := web.Job{
		ID: "job-fail", Name: "Hospital", Date: time.Now().UTC(), Status: web.StatusPending,
		Data: web.JobData{Keywords: []string{"Hospital"}, Lang: "pt", Zoom: 15, Lat: "-16.6", Lon: "-49.2", Radius: 5000, Depth: 1, MaxTime: time.Minute},
	}
	if err := svc.Create(context.Background(), &job); err != nil {
		t.Fatal(err)
	}

	w := &webrunner{
		svc: svc,
		cfg: &runner.Config{DataFolder: dir, Concurrency: 1},
		setupMate: func(context.Context, *os.File, *web.Job, *resume.IdentitySet, bool) (mateRunner, error) {
			return fakeMate{start: func(context.Context, ...scrapemate.IJob) error {
				return errors.New("could not get driver instance")
			}}, nil
		},
	}

	if err := w.scrapeJob(context.Background(), &job); err == nil {
		t.Fatal("expected browser error")
	}

	got, err := svc.Get(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}

	if got.Status != web.StatusFailed {
		t.Fatalf("status = %q, want failed", got.Status)
	}
}

func TestOpenJobResultsOnEmptyFileWritesHeader(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "empty.csv")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	file, ids, writeHeader, err := openJobResults(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	if !writeHeader {
		t.Fatal("empty file must be treated as new")
	}

	if ids == nil || ids.Has("https://maps.example/a") {
		t.Fatal("empty file must not carry identities")
	}
}

type fakeMate struct {
	onClose func()
	start   func(context.Context, ...scrapemate.IJob) error
}

func (m fakeMate) Start(ctx context.Context, jobs ...scrapemate.IJob) error {
	if m.start != nil {
		return m.start(ctx, jobs...)
	}

	return nil
}

func (m fakeMate) Close() error {
	if m.onClose != nil {
		m.onClose()
	}

	return nil
}

type memoryJobRepo struct {
	mu   sync.Mutex
	jobs map[string]web.Job
}

func (r *memoryJobRepo) Get(_ context.Context, id string) (web.Job, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.jobs[id], nil
}

func (r *memoryJobRepo) Create(_ context.Context, job *web.Job) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.jobs == nil {
		r.jobs = make(map[string]web.Job)
	}

	r.jobs[job.ID] = *job

	return nil
}

func (r *memoryJobRepo) Delete(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	delete(r.jobs, id)
	return nil
}

func (r *memoryJobRepo) Select(_ context.Context, params web.SelectParams) ([]web.Job, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	var jobs []web.Job

	for id := range r.jobs {
		job := r.jobs[id]

		if params.Status == "" || job.Status == params.Status {
			jobs = append(jobs, job)
		}
	}

	// Sort by created_at DESC (Date)
	for i := 0; i < len(jobs); i++ {
		for j := i + 1; j < len(jobs); j++ {
			if jobs[i].Date.Before(jobs[j].Date) || (jobs[i].Date.Equal(jobs[j].Date) && jobs[i].ID < jobs[j].ID) {
				jobs[i], jobs[j] = jobs[j], jobs[i]
			}
		}
	}

	if params.Offset > 0 {
		if params.Offset > len(jobs) {
			jobs = nil
		} else {
			jobs = jobs[params.Offset:]
		}
	}

	if params.Limit > 0 && len(jobs) > params.Limit {
		jobs = jobs[:params.Limit]
	}

	return jobs, nil
}

func (r *memoryJobRepo) Count(_ context.Context, params web.SelectParams) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	count := 0

	for id := range r.jobs {
		job := r.jobs[id]
		if params.Status == "" || job.Status == params.Status {
			count++
		}
	}

	return count, nil
}

func (r *memoryJobRepo) Update(_ context.Context, job *web.Job) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.jobs[job.ID] = *job
	return nil
}
