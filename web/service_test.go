//nolint:testpackage // shares the internal web test package with web_test.go
package web

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeCSV(t *testing.T, dir, id, content string) {
	t.Helper()

	if err := os.WriteFile(filepath.Join(dir, id+".csv"), []byte(content), 0o600); err != nil {
		t.Fatalf("write csv: %v", err)
	}
}

func TestGetPlacesParsesCSV(t *testing.T) {
	dir := t.TempDir()
	svc := NewService(nil, dir)

	csv := "title,address,latitude,longitude,link,category,phone,website,review_rating\n" +
		"Coffee Place,1 Main St,37.7749,-122.4194,http://maps/1,cafe,555,http://web,4.5\n"
	writeCSV(t, dir, "job-1", csv)

	places, err := svc.GetPlaces(context.Background(), "job-1")
	if err != nil {
		t.Fatalf("GetPlaces: %v", err)
	}

	if len(places) != 1 {
		t.Fatalf("expected 1 place, got %d", len(places))
	}

	p := places[0]
	if p.Title != "Coffee Place" || p.Latitude != 37.7749 || p.Longitude != -122.4194 || !p.Located {
		t.Fatalf("unexpected place: %+v", p)
	}

	if p.ReviewRating != 4.5 {
		t.Fatalf("unexpected rating: %v", p.ReviewRating)
	}
}

func TestGetPlacesKeepsRowsWithoutCoordsOffTheMap(t *testing.T) {
	dir := t.TempDir()
	svc := NewService(nil, dir)

	csv := "title,latitude,longitude\n" +
		"No Coords,,\n" +
		"Zero,0,0\n" +
		"Bad,abc,def\n" +
		"Good,1.5,2.5\n"
	writeCSV(t, dir, "job-2", csv)

	places, err := svc.GetPlaces(context.Background(), "job-2")
	if err != nil {
		t.Fatalf("GetPlaces: %v", err)
	}

	if len(places) != 4 {
		t.Fatalf("expected 4 places, got %d: %+v", len(places), places)
	}

	for _, p := range places {
		if p.Title == "Good" {
			if !p.Located || p.Latitude != 1.5 || p.Longitude != 2.5 {
				t.Fatalf("located place: %+v", p)
			}

			continue
		}

		if p.Located || p.Latitude != 0 || p.Longitude != 0 {
			t.Fatalf("unlocated place should not carry coordinates: %+v", p)
		}
	}
}

func TestGetPlacesSkipsNonFiniteAndOutOfRangeCoords(t *testing.T) {
	dir := t.TempDir()
	svc := NewService(nil, dir)

	csv := "title,latitude,longitude,review_rating\n" +
		"NaN,NaN,2.5,3\n" +
		"Inf,Inf,2.5,3\n" +
		"OutOfRange,91,200,3\n" +
		"BadRating,1.5,2.5,NaN\n" +
		"Good,1.5,2.5,4.5\n"
	writeCSV(t, dir, "job-nf", csv)

	places, err := svc.GetPlaces(context.Background(), "job-nf")
	if err != nil {
		t.Fatalf("GetPlaces: %v", err)
	}

	if len(places) != 5 {
		t.Fatalf("expected 5 places, got %d: %+v", len(places), places)
	}

	for _, p := range places {
		switch p.Title {
		case "BadRating":
			if !p.Located || p.ReviewRating != 0 {
				t.Fatalf("bad rating should stay on the map with rating 0: %+v", p)
			}
		case "Good":
			if !p.Located || p.ReviewRating != 4.5 {
				t.Fatalf("good place: %+v", p)
			}
		default:
			if p.Located || p.Latitude != 0 || p.Longitude != 0 {
				t.Fatalf("unusable coordinates should stay off the map: %+v", p)
			}
		}
	}
}

func TestGetPlacesMergesDuplicatesByMapLink(t *testing.T) {
	dir := t.TempDir()
	svc := NewService(nil, dir)

	csv := "title,address,latitude,longitude,link,phone,website,emails,review_rating,review_count\n" +
		"Clinica Alfa,Rua 1,-16.7,-49.26,https://maps.example/alfa,,https://alfa.example,,4.2,3\n" +
		"Clinica Alfa,Rua 1,, ,https://maps.example/alfa,62999990000,,ana@alfa.example,4.8,20\n" +
		"Outra,Rua 2,-16.71,-49.27,https://maps.example/beta,6233330000,,,4.0,1\n"
	writeCSV(t, dir, "job-dup", csv)

	places, err := svc.GetPlaces(context.Background(), "job-dup")
	if err != nil {
		t.Fatalf("GetPlaces: %v", err)
	}

	if len(places) != 2 {
		t.Fatalf("expected 2 places after merge, got %d: %+v", len(places), places)
	}

	alfa := places[0]
	if alfa.Link != "https://maps.example/alfa" {
		t.Fatalf("first place should stay the first company: %+v", alfa)
	}

	if alfa.Phone != "62999990000" || alfa.Website != "https://alfa.example" || alfa.Emails != "ana@alfa.example" {
		t.Fatalf("merge should keep the filled fields: %+v", alfa)
	}

	if !alfa.Located || alfa.ReviewCount != 20 || alfa.ReviewRating != 4.8 {
		t.Fatalf("merge should keep the location and the richer rating: %+v", alfa)
	}
}

func TestGetPlacesMissingCSV(t *testing.T) {
	svc := NewService(nil, t.TempDir())

	if _, err := svc.GetPlaces(context.Background(), "missing"); err == nil {
		t.Fatal("expected error for missing csv")
	}
}

func TestGetPlacesRejectsTraversal(t *testing.T) {
	svc := NewService(nil, t.TempDir())

	if _, err := svc.GetPlaces(context.Background(), "../etc/passwd"); err == nil {
		t.Fatal("expected error for path traversal")
	}
}

type mockJobRepo struct {
	jobs []Job
}

type legacyJobRepo struct {
	jobs []Job
}

func (r *legacyJobRepo) Get(_ context.Context, _ string) (Job, error) {
	return Job{}, nil
}

func (r *legacyJobRepo) Create(_ context.Context, _ *Job) error {
	return nil
}

func (r *legacyJobRepo) Delete(_ context.Context, _ string) error {
	return nil
}

func (r *legacyJobRepo) Update(_ context.Context, _ *Job) error {
	return nil
}

func (r *legacyJobRepo) Select(_ context.Context, params SelectParams) ([]Job, error) {
	jobs := r.jobs

	if params.Offset > 0 {
		jobs = jobs[params.Offset:]
	}

	if params.Limit > 0 && len(jobs) > params.Limit {
		jobs = jobs[:params.Limit]
	}

	return jobs, nil
}

func (r *mockJobRepo) Get(_ context.Context, _ string) (Job, error) {
	return Job{}, nil
}

func (r *mockJobRepo) Create(_ context.Context, _ *Job) error {
	return nil
}

func (r *mockJobRepo) Delete(_ context.Context, _ string) error {
	return nil
}

func (r *mockJobRepo) Update(_ context.Context, _ *Job) error {
	return nil
}

func (r *mockJobRepo) Select(_ context.Context, params SelectParams) ([]Job, error) {
	var res []Job

	for i := range r.jobs {
		j := r.jobs[i]

		if params.Status == "" || j.Status == params.Status {
			res = append(res, j)
		}
	}

	if params.Offset > 0 {
		if params.Offset > len(res) {
			res = nil
		} else {
			res = res[params.Offset:]
		}
	}

	if params.Limit > 0 && len(res) > params.Limit {
		res = res[:params.Limit]
	}

	return res, nil
}

func (r *mockJobRepo) Count(_ context.Context, params SelectParams) (int, error) {
	count := 0

	for i := range r.jobs {
		j := r.jobs[i]

		if params.Status == "" || j.Status == params.Status {
			count++
		}
	}

	return count, nil
}

func TestListJobsPagination(t *testing.T) {
	repo := &mockJobRepo{}
	for i := 0; i < 45; i++ {
		repo.jobs = append(repo.jobs, Job{})
	}

	svc := NewService(repo, t.TempDir())

	// Test page 1
	page, err := svc.ListJobs(context.Background(), 1, 20)
	if err != nil {
		t.Fatalf("ListJobs: %v", err)
	}

	if len(page.Jobs) != 20 {
		t.Errorf("expected 20 jobs, got %d", len(page.Jobs))
	}

	if page.CurrentPage != 1 || page.TotalPages != 3 || page.Total != 45 {
		t.Errorf("unexpected pagination metadata: %+v", page)
	}

	// Test page 2
	page, err = svc.ListJobs(context.Background(), 2, 20)
	if err != nil {
		t.Fatalf("ListJobs: %v", err)
	}

	if len(page.Jobs) != 20 {
		t.Errorf("expected 20 jobs on page 2, got %d", len(page.Jobs))
	}

	if page.CurrentPage != 2 {
		t.Errorf("expected current page 2, got %d", page.CurrentPage)
	}

	// Test page 3 (last page)
	page, err = svc.ListJobs(context.Background(), 3, 20)
	if err != nil {
		t.Fatalf("ListJobs: %v", err)
	}

	if len(page.Jobs) != 5 {
		t.Errorf("expected 5 jobs on page 3, got %d", len(page.Jobs))
	}

	if page.CurrentPage != 3 || page.HasNext != false {
		t.Errorf("unexpected metadata on page 3: %+v", page)
	}

	// Test invalid low page
	page, err = svc.ListJobs(context.Background(), -1, 20)
	if err != nil {
		t.Fatalf("ListJobs: %v", err)
	}

	if page.CurrentPage != 1 || len(page.Jobs) != 20 {
		t.Errorf("expected page -1 to clamp to 1")
	}

	// Test excessively high page
	page, err = svc.ListJobs(context.Background(), 999, 20)
	if err != nil {
		t.Fatalf("ListJobs: %v", err)
	}

	if page.CurrentPage != 3 || len(page.Jobs) != 5 {
		t.Errorf("expected page 999 to clamp to 3, got %d with %d jobs", page.CurrentPage, len(page.Jobs))
	}
}

func TestListJobsEmpty(t *testing.T) {
	repo := &mockJobRepo{}
	svc := NewService(repo, t.TempDir())

	page, err := svc.ListJobs(context.Background(), 1, 20)
	if err != nil {
		t.Fatalf("ListJobs: %v", err)
	}

	if len(page.Jobs) != 0 {
		t.Errorf("expected 0 jobs, got %d", len(page.Jobs))
	}

	if page.CurrentPage != 1 || page.TotalPages != 1 || page.HasPrev || page.HasNext {
		t.Errorf("unexpected pagination metadata for empty dataset: %+v", page)
	}
}

func TestListJobsSupportsLegacyRepositoryWithoutCount(t *testing.T) {
	repo := &legacyJobRepo{jobs: make([]Job, 21)}
	svc := NewService(repo, t.TempDir())

	page, err := svc.ListJobs(context.Background(), 2, 20)
	if err != nil {
		t.Fatalf("ListJobs: %v", err)
	}

	if page.Total != 21 || len(page.Jobs) != 1 {
		t.Fatalf("unexpected page: %+v", page)
	}
}

func TestTodayHoursUsesTheWeekday(t *testing.T) {
	raw := `{"Monday":["9 AM–6 PM"],"segunda-feira":["8h–12h"],"Sunday":["Fechado"]}`
	monday := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)

	if got := todayHours(raw, monday); got != "9 AM–6 PM" {
		t.Fatalf("monday hours = %q", got)
	}

	sunday := time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)
	if got := todayHours(raw, sunday); got != "Fechado" {
		t.Fatalf("sunday hours = %q", got)
	}

	if got := todayHours("", monday); got != "" {
		t.Fatalf("empty hours = %q", got)
	}
}

func TestOwnerNameReadsGoogleJSON(t *testing.T) {
	if got := ownerName(`{"id":"1","name":"Ana Costa","link":""}`); got != "Ana Costa" {
		t.Fatalf("owner = %q", got)
	}

	if got := ownerName(""); got != "" {
		t.Fatalf("empty owner = %q", got)
	}
}

func TestGetPlacesReadsOwnerAndHours(t *testing.T) {
	dir := t.TempDir()
	svc := NewService(nil, dir)

	hours := `{"Monday":["9 AM–6 PM"],"Tuesday":["9 AM–6 PM"],"Wednesday":["9 AM–6 PM"],"Thursday":["9 AM–6 PM"],"Friday":["9 AM–6 PM"],"Saturday":["9 AM–6 PM"],"Sunday":["9 AM–6 PM"]}`
	var buf strings.Builder
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"title", "latitude", "longitude", "link", "open_hours", "owner"})
	_ = w.Write([]string{"Clinica Alfa", "-16.7", "-49.26", "https://maps.example/alfa", hours, `{"id":"1","name":"Ana Costa","link":""}`})
	w.Flush()
	writeCSV(t, dir, "job-hours", buf.String())

	places, err := svc.GetPlaces(context.Background(), "job-hours")
	if err != nil {
		t.Fatalf("GetPlaces: %v", err)
	}

	if len(places) != 1 {
		t.Fatalf("places = %+v", places)
	}

	if places[0].Owner != "Ana Costa" {
		t.Fatalf("owner = %q", places[0].Owner)
	}

	if places[0].Hours != "9 AM–6 PM" {
		t.Fatalf("hours = %q", places[0].Hours)
	}
}
