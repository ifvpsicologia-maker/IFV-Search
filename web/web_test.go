//nolint:testpackage // tests unexported handlers (viewJob, requestWithID, securityHeaders) directly
package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type mutableJobRepo struct {
	mockJobRepo
}

func (r *mutableJobRepo) Create(_ context.Context, job *Job) error {
	r.jobs = append([]Job{*job}, r.jobs...)

	return nil
}

func (r *mutableJobRepo) Delete(_ context.Context, id string) error {
	for i := range r.jobs {
		if r.jobs[i].ID == id {
			r.jobs = append(r.jobs[:i], r.jobs[i+1:]...)

			break
		}
	}

	return nil
}

func paginatedJobs(count int) []Job {
	jobs := make([]Job, count)

	for i := range jobs {
		jobs[i] = Job{
			ID:   fmt.Sprintf("00000000-0000-0000-0000-%012d", i+1),
			Name: fmt.Sprintf("job-%d", i+1),
		}
	}

	return jobs
}

func newTestServer(t *testing.T, dir string) *Server {
	t.Helper()

	srv, err := New(NewService(nil, dir), ":0")
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	return srv
}

func TestViewJobRendersPlaces(t *testing.T) {
	dir := t.TempDir()
	id := "11111111-1111-1111-1111-111111111111"

	csv := "title,latitude,longitude\nPlace,1.5,2.5\n"
	if err := os.WriteFile(filepath.Join(dir, id+".csv"), []byte(csv), 0o600); err != nil {
		t.Fatalf("write csv: %v", err)
	}

	srv := newTestServer(t, dir)

	req := requestWithID(httptest.NewRequest(http.MethodGet, "/view?id="+id, http.NoBody))
	rec := httptest.NewRecorder()
	srv.viewJob(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	body := rec.Body.String()
	for _, want := range []string{`id="map-modal"`, `initJobMap()`, `"title":"Place"`, `"latitude":1.5`} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q:\n%s", want, body)
		}
	}
}

func TestViewJobEmptyState(t *testing.T) {
	srv := newTestServer(t, t.TempDir())

	id := "22222222-2222-2222-2222-222222222222"
	req := requestWithID(httptest.NewRequest(http.MethodGet, "/view?id="+id, http.NoBody))
	rec := httptest.NewRecorder()
	srv.viewJob(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	body := rec.Body.String()
	if !strings.Contains(body, "var places = [];") {
		t.Fatalf("expected empty places array, got:\n%s", body)
	}
}

func TestViewJobInvalidID(t *testing.T) {
	srv := newTestServer(t, t.TempDir())

	req := requestWithID(httptest.NewRequest(http.MethodGet, "/view?id=not-a-uuid", http.NoBody))
	rec := httptest.NewRecorder()
	srv.viewJob(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d", rec.Code)
	}
}

func TestSecurityHeadersAllowMapResources(t *testing.T) {
	handler := securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	csp := rec.Header().Get("Content-Security-Policy")
	for _, want := range []string{"tile.openstreetmap.org"} {
		if !strings.Contains(csp, want) {
			t.Fatalf("CSP missing %q: %s", want, csp)
		}
	}

	if strings.Contains(csp, "cdnjs.cloudflare.com") {
		t.Fatalf("CSP still allows the Leaflet CDN: %s", csp)
	}
}

func newTestServerWithRepo(t *testing.T, repo JobRepository) *Server {
	t.Helper()

	srv, err := New(NewService(repo, t.TempDir()), ":0")
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	return srv
}

func TestGetJobsHTMXTriggerIsPollingOnly(t *testing.T) {
	srv := newTestServerWithRepo(t, &mockJobRepo{jobs: paginatedJobs(1)})

	req := httptest.NewRequest(http.MethodGet, "/jobs", http.NoBody)
	rec := httptest.NewRecorder()
	srv.getJobs(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	body := rec.Body.String()

	// The returned tbody must only poll; it must NOT contain "load" in hx-trigger
	// because load on an outerHTML-swapped element would cause an immediate reload loop.
	if strings.Contains(body, `hx-trigger="load`) {
		t.Fatal("job_rows.html must not use hx-trigger=\"load\" — it causes an HTMX outerHTML reload loop")
	}

	if !strings.Contains(body, `hx-trigger="every 10s"`) {
		t.Fatal("job_rows.html must use hx-trigger=\"every 10s\" for periodic polling")
	}

	if !strings.Contains(body, `hx-delete="/delete?id=00000000-0000-0000-0000-000000000001&page=1"`) {
		t.Fatalf("delete request must preserve the current page: %s", body)
	}

	if !strings.Contains(body, `hx-target="#job-tbody"`) {
		t.Fatal("delete request must replace the paginated job body")
	}
}

func TestIndexScrapeFormReplacesPaginatedJobs(t *testing.T) {
	srv := newTestServer(t, t.TempDir())

	req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	rec := httptest.NewRecorder()
	srv.index(rec, req)

	body := rec.Body.String()
	if !strings.Contains(body, `hx-target="#job-tbody"`) {
		t.Fatal("scrape form must target the paginated job body")
	}

	if !strings.Contains(body, `hx-swap="outerHTML"`) {
		t.Fatal("scrape form must replace the paginated job body")
	}
}

func TestScrapeRendersFirstPageAfterCreatingJob(t *testing.T) {
	repo := &mutableJobRepo{mockJobRepo: mockJobRepo{jobs: paginatedJobs(20)}}
	srv := newTestServerWithRepo(t, repo)

	form := url.Values{
		"name":      {"new-job"},
		"maxtime":   {"4m"},
		"keywords":  {"coffee"},
		"lang":      {"en"},
		"zoom":      {"15"},
		"radius":    {"10000"},
		"latitude":  {"0"},
		"longitude": {"0"},
		"depth":     {"10"},
	}
	req := httptest.NewRequest(http.MethodPost, "/scrape", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	rec := httptest.NewRecorder()
	srv.scrape(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	body := rec.Body.String()
	if !strings.Contains(body, `<tbody id="job-tbody"`) {
		t.Fatal("scrape response must contain the complete paginated job body")
	}

	if !strings.Contains(body, "new-job") || !strings.Contains(body, "Page 1 of 2") {
		t.Fatalf("unexpected scrape response: %s", body)
	}

	if rows := strings.Count(body, "<tr>"); rows != 20 {
		t.Fatalf("got %d rows, want 20", rows)
	}
}

func TestDeleteRendersClampedCurrentPage(t *testing.T) {
	repo := &mutableJobRepo{mockJobRepo: mockJobRepo{jobs: paginatedJobs(21)}}
	srv := newTestServerWithRepo(t, repo)
	deletedJob := repo.jobs[20]

	req := httptest.NewRequest(
		http.MethodDelete,
		"/delete?id="+deletedJob.ID+"&page=2",
		http.NoBody,
	)
	req = requestWithID(req)
	rec := httptest.NewRecorder()
	srv.delete(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	body := rec.Body.String()
	if !strings.Contains(body, `<tbody id="job-tbody"`) {
		t.Fatal("delete response must contain the complete paginated job body")
	}

	if strings.Contains(body, deletedJob.Name) {
		t.Fatalf("delete response still contains %q", deletedJob.Name)
	}

	if rows := strings.Count(body, "<tr>"); rows != 20 {
		t.Fatalf("got %d rows, want 20", rows)
	}
}

type markMemory struct {
	mockJobRepo
	marks map[string]PlaceMark
}

func (m *markMemory) ListMarks(context.Context) ([]PlaceMark, error) {
	marks := []PlaceMark{}

	for _, mark := range m.marks {
		marks = append(marks, mark)
	}

	return marks, nil
}

func (m *markMemory) SaveMark(_ context.Context, mark PlaceMark) error {
	mark.Normalize()

	if err := mark.Validate(); err != nil {
		return err
	}

	if m.marks == nil {
		m.marks = map[string]PlaceMark{}
	}

	if mark.Empty() {
		delete(m.marks, mark.Key)

		return nil
	}

	m.marks[mark.Key] = mark

	return nil
}

func TestPutMarkThenGetReturnsIt(t *testing.T) {
	srv := newTestServerWithRepo(t, &markMemory{})

	put := httptest.NewRequest(http.MethodPut, "/api/v1/marks", bytes.NewBufferString(
		`{"key":"https://maps.example/clinica","status":"do_not_contact","note":"pediu para sair"}`,
	))
	session := openSession(t, srv)
	put.AddCookie(session)
	putRec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(putRec, put)

	if putRec.Code != http.StatusNoContent && putRec.Code != http.StatusOK {
		t.Fatalf("PUT status %d body %s", putRec.Code, putRec.Body.String())
	}

	get := httptest.NewRequest(http.MethodGet, "/api/v1/marks", http.NoBody)
	get.AddCookie(session)
	getRec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(getRec, get)

	if getRec.Code != http.StatusOK {
		t.Fatalf("GET status %d body %s", getRec.Code, getRec.Body.String())
	}

	var marks []PlaceMark
	if err := json.Unmarshal(getRec.Body.Bytes(), &marks); err != nil {
		t.Fatalf("decode: %v body %s", err, getRec.Body.String())
	}

	if len(marks) != 1 || marks[0].Status != MarkDoNotContact || marks[0].Note != "pediu para sair" {
		t.Fatalf("marks = %+v", marks)
	}
}

func TestStopJobMarksItStoppedAndKeepsTheRecord(t *testing.T) {
	const id = "33333333-3333-3333-3333-333333333333"

	repo := &stopRepo{job: Job{
		ID:     id,
		Name:   "dentistas",
		Status: StatusWorking,
		Date:   time.Now().UTC(),
	}}
	srv := newTestServerWithRepo(t, repo)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/jobs/"+id+"/stop", http.NoBody)
	req.AddCookie(openSession(t, srv))
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status %d, want 204; body %s", rec.Code, rec.Body.String())
	}

	if repo.job.Status != StatusStopped {
		t.Fatalf("status = %q, want stopped", repo.job.Status)
	}

	if repo.job.ID != id {
		t.Fatalf("job was replaced: %+v", repo.job)
	}
}

func TestStopFinishedJobStaysFinished(t *testing.T) {
	const id = "44444444-4444-4444-4444-444444444444"

	repo := &stopRepo{job: Job{ID: id, Name: "dentistas", Status: StatusOK}}
	srv := newTestServerWithRepo(t, repo)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/jobs/"+id+"/stop", http.NoBody)
	req.AddCookie(openSession(t, srv))
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status %d, want 409; body %s", rec.Code, rec.Body.String())
	}

	if repo.job.Status != StatusOK {
		t.Fatalf("finished job changed to %q", repo.job.Status)
	}
}

func TestJobListScriptOffersResumeAndRestart(t *testing.T) {
	body, err := os.ReadFile("static/js/mazyos.js")
	if err != nil {
		t.Fatal(err)
	}

	script := string(body)

	for _, piece := range []string{
		"data-resume",
		"data-restart",
		">Retomar<",
		"Reiniciar?",
		"/resume",
		"/restart",
		"pendingRestart",
		"3000",
	} {
		if !strings.Contains(script, piece) {
			t.Fatalf("script missing %q", piece)
		}
	}
}

func TestResumeStoppedJobKeepsCSVAndQueuesIt(t *testing.T) {
	const id = "55555555-5555-4555-8555-555555555555"

	dir := t.TempDir()
	path := filepath.Join(dir, id+".csv")
	body := []byte("link,title\nhttps://maps.example/a,Clinica A\n")
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}

	repo := &stopRepo{job: Job{
		ID: id, Name: "Hospital · Setor oeste", Status: StatusStopped,
		Date: time.Date(2026, 12, 15, 21, 54, 0, 0, time.UTC),
		Data: JobData{Keywords: []string{"Hospital"}, Email: true},
	}}
	srv, err := New(NewService(repo, dir), ":0")
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/jobs/"+id+"/resume", http.NoBody)
	req.AddCookie(openSession(t, srv))
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status %d, want 204; body %s", rec.Code, rec.Body.String())
	}

	if repo.job.Status != StatusPending {
		t.Fatalf("status = %q, want pending", repo.job.Status)
	}

	if !repo.job.Date.Equal(time.Date(2026, 12, 15, 21, 54, 0, 0, time.UTC)) {
		t.Fatalf("date changed: %s", repo.job.Date)
	}

	if len(repo.job.Data.Keywords) != 1 || repo.job.Data.Keywords[0] != "Hospital" || !repo.job.Data.Email {
		t.Fatalf("settings changed: %+v", repo.job.Data)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != string(body) {
		t.Fatalf("csv = %q, want it unchanged", got)
	}
}

func TestResumeFinishedJobStaysFinished(t *testing.T) {
	const id = "66666666-6666-4666-8666-666666666666"

	repo := &stopRepo{job: Job{ID: id, Name: "dentistas", Status: StatusOK}}
	srv := newTestServerWithRepo(t, repo)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/jobs/"+id+"/resume", http.NoBody)
	req.AddCookie(openSession(t, srv))
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status %d, want 409; body %s", rec.Code, rec.Body.String())
	}

	if !strings.Contains(rec.Body.String(), "a busca não está parada") {
		t.Fatalf("body = %s", rec.Body.String())
	}

	if repo.job.Status != StatusOK {
		t.Fatalf("status changed to %q", repo.job.Status)
	}
}

func TestRestartStoppedJobDeletesCSVAndQueuesIt(t *testing.T) {
	const id = "77777777-7777-4777-8777-777777777777"

	dir := t.TempDir()
	path := filepath.Join(dir, id+".csv")
	if err := os.WriteFile(path, []byte("link\nhttps://maps.example/a\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	repo := &stopRepo{job: Job{ID: id, Name: "Hospital", Status: StatusFailed}}
	srv, err := New(NewService(repo, dir), ":0")
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/jobs/"+id+"/restart", http.NoBody)
	req.AddCookie(openSession(t, srv))
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status %d, want 204; body %s", rec.Code, rec.Body.String())
	}

	if repo.job.Status != StatusPending {
		t.Fatalf("status = %q, want pending", repo.job.Status)
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("csv still present: %v", err)
	}
}

func TestRestartWorkingJobDoesNotDeleteCSV(t *testing.T) {
	const id = "88888888-8888-4888-8888-888888888888"

	dir := t.TempDir()
	path := filepath.Join(dir, id+".csv")
	if err := os.WriteFile(path, []byte("link\nhttps://maps.example/a\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	repo := &stopRepo{job: Job{ID: id, Name: "Hospital", Status: StatusWorking}}
	srv, err := New(NewService(repo, dir), ":0")
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/jobs/"+id+"/restart", http.NoBody)
	req.AddCookie(openSession(t, srv))
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status %d, want 409; body %s", rec.Code, rec.Body.String())
	}

	if repo.job.Status != StatusWorking {
		t.Fatalf("status changed to %q", repo.job.Status)
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("csv removed: %v", err)
	}
}

func TestResumeWithoutSessionStaysOut(t *testing.T) {
	const id = "99999999-9999-4999-8999-999999999999"

	srv := newTestServerWithRepo(t, &stopRepo{job: Job{ID: id, Name: "Hospital", Status: StatusStopped}})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/jobs/"+id+"/resume", http.NoBody)
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401", rec.Code)
	}
}

func TestResumeInvalidIDIs422(t *testing.T) {
	srv := newTestServerWithRepo(t, &stopRepo{job: Job{Name: "Hospital", Status: StatusStopped}})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/jobs/nao-e-uuid/resume", http.NoBody)
	req.AddCookie(openSession(t, srv))
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d, want 422; body %s", rec.Code, rec.Body.String())
	}
}

type missingJobRepo struct{ mockJobRepo }

func (r *missingJobRepo) Get(context.Context, string) (Job, error) {
	return Job{}, errors.New("not found")
}

func TestResumeMissingJobIs404(t *testing.T) {
	srv := newTestServerWithRepo(t, &missingJobRepo{})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/jobs/aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa/resume", http.NoBody)
	req.AddCookie(openSession(t, srv))
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d, want 404; body %s", rec.Code, rec.Body.String())
	}
}

type stopRepo struct {
	mockJobRepo
	job Job
}

func (r *stopRepo) Get(context.Context, string) (Job, error) {
	return r.job, nil
}

func (r *stopRepo) Update(_ context.Context, job *Job) error {
	r.job = *job

	return nil
}

func TestPutMarkStoresCallbackDate(t *testing.T) {
	srv := newTestServerWithRepo(t, &markMemory{})

	put := httptest.NewRequest(http.MethodPut, "/api/v1/marks", bytes.NewBufferString(
		`{"key":"https://maps.example/clinica","status":"contacted","note":"ligar de novo","callback_on":"2026-12-20"}`,
	))
	session := openSession(t, srv)
	put.AddCookie(session)
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, put)

	if rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("PUT status %d body %s", rec.Code, rec.Body.String())
	}

	get := httptest.NewRequest(http.MethodGet, "/api/v1/marks", http.NoBody)
	get.AddCookie(session)
	getRec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(getRec, get)

	var marks []PlaceMark
	if err := json.Unmarshal(getRec.Body.Bytes(), &marks); err != nil {
		t.Fatalf("decode: %v body %s", err, getRec.Body.String())
	}

	if len(marks) != 1 || marks[0].CallbackOn != "2026-12-20" || marks[0].Status != MarkContacted {
		t.Fatalf("marks = %+v", marks)
	}
}

func TestPutMarkRejectsBadCallbackDate(t *testing.T) {
	srv := newTestServerWithRepo(t, &markMemory{})

	req := httptest.NewRequest(http.MethodPut, "/api/v1/marks", bytes.NewBufferString(
		`{"key":"https://maps.example/clinica","callback_on":"amanha"}`,
	))
	req.AddCookie(openSession(t, srv))
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d, want 422; body %s", rec.Code, rec.Body.String())
	}
}

func TestPutMarkRejectsUnknownStatus(t *testing.T) {
	srv := newTestServerWithRepo(t, &markMemory{})

	req := httptest.NewRequest(http.MethodPut, "/api/v1/marks", bytes.NewBufferString(
		`{"key":"https://maps.example/clinica","status":"interessado"}`,
	))
	req.AddCookie(openSession(t, srv))
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d, want 422; body %s", rec.Code, rec.Body.String())
	}
}
