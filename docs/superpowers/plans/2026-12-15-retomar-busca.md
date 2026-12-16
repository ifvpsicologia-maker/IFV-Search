# Retomar e reiniciar uma busca Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Uma busca interrompida ou que falhou ganha **Retomar** (mantém o CSV e acrescenta empresas novas) e **Reiniciar** (apaga o CSV e faz a mesma pesquisa de novo).

**Architecture:** A API só devolve a busca para `pending` e, no reinício, apaga o CSV. O executor que já pega uma busca `pending` por vez abre o CSV em acréscimo quando ele já tem conteúdo e usa o `IdentitySet` existente como deduplicador. A tela troca **Parar** por esses dois botões.

**Tech Stack:** Go, `net/http`, SQLite via `web.Service`, `runner/resume`, JavaScript embutido em `web/static/js/mazyos.js`.

## Global Constraints

- Botões **Retomar** e **Reiniciar** só em status `stopped` e `failed`.
- **Reiniciar** mostra **Reiniciar?** no primeiro clique e executa no segundo. Depois de 3 segundos sem o segundo clique, volta a **Reiniciar**.
- `pending` e `working` continuam só com **Parar**. `ok` não mostra esses botões.
- Nome, `Job.Data`, data de criação e `place_marks` não mudam.
- `POST /api/v1/jobs/{id}/resume` e `POST /api/v1/jobs/{id}/restart`.
- Sem sessão: 401. ID inválido: 422. Busca inexistente: 404.
- Status diferente de `stopped` e `failed`: 409 com a mensagem `a busca não está parada`.
- Sucesso: 204 e status `pending`.
- `resume` não trunca o CSV. `restart` apaga `{id}.csv` antes de gravar `pending`. Se apagar falha, o status não muda e a resposta é 500.
- CSV ausente ou com tamanho zero: criar com cabeçalho. CSV com conteúdo: abrir em acréscimo, sem segundo cabeçalho, identidades carregadas com `resume.LoadResultIdentities`.
- Deduplicador: `*resume.IdentitySet`. Escritor: `resume.NewCSVAppendWriter`. Não usar `os.Create` num arquivo que já tem conteúdo.
- Falha ao abrir o navegador (`mate.Start` retorna erro que não é cancelamento nem prazo) grava `failed`, não `working`.
- Continua uma busca por vez (`SelectPending` com limite 1).
- Não retomar a rolagem do Google. Não colocar esses botões numa busca `ok`.
- O teste antigo `TestIndexScrapeFormReplacesPaginatedJobs` já falha. Não mexer nele. Rodar os testes pelo nome.
- Go está em `C:\Users\USER\AppData\Local\Programs\Go\bin\go.exe`.

---

### Task 1: API de retomar e reiniciar

**Files:**
- Modify: `web/service.go` (método novo ao lado de `Delete`, por volta da linha 100)
- Modify: `web/web.go` (rotas ao lado de `/api/v1/jobs/{id}/stop`, por volta da linha 106; handlers ao lado de `apiStopJob`, por volta da linha 790)
- Test: `web/web_test.go` (ao lado de `TestStopFinishedJobStaysFinished`)

**Interfaces:**
- Consumes: `Service.csvPath`, `Service.Update`, `getIDFromRequest`, `requestWithID`, `openSession`, `stopRepo`
- Produces:
  - `func (s *Service) RemoveCSV(id string) error`
  - `POST /api/v1/jobs/{id}/resume`
  - `POST /api/v1/jobs/{id}/restart`

- [ ] **Step 1: Write the failing test**

Acrescentar em `web/web_test.go`:

```go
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

func (missingJobRepo) Get(context.Context, string) (Job, error) {
	return Job{}, errors.New("not found")
}

func TestResumeMissingJobIs404(t *testing.T) {
	srv := newTestServerWithRepo(t, missingJobRepo{})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/jobs/aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa/resume", http.NoBody)
	req.AddCookie(openSession(t, srv))
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d, want 404; body %s", rec.Code, rec.Body.String())
	}
}
```

Garantir os imports `errors`, `os`, `path/filepath` e `strings` em `web/web_test.go`.

- [ ] **Step 2: Run test to verify it fails**

Run from `IFV-Search-cursor`:

```powershell
& "$env:LOCALAPPDATA\Programs\Go\bin\go.exe" test ./web -run "TestResume|TestRestart" -count=1
```

Expected: FAIL porque a rota ainda não existe (404, não 204).

- [ ] **Step 3: Write minimal implementation**

Em `web/service.go`, depois de `Delete`:

```go
// RemoveCSV deletes the job's result file. A missing file is not an error.
func (s *Service) RemoveCSV(id string) error {
	datapath, err := s.csvPath(id)
	if err != nil {
		return err
	}

	if err := os.Remove(datapath); err != nil && !os.IsNotExist(err) {
		return err
	}

	return nil
}
```

Em `web/web.go`, copiar o bloco de `/stop` duas vezes, trocando o caminho e o handler:

```go
mux.HandleFunc("/api/v1/jobs/{id}/resume", func(w http.ResponseWriter, r *http.Request) {
	r = requestWithID(r)

	if r.Method != http.MethodPost {
		renderJSON(w, http.StatusMethodNotAllowed, apiError{
			Code:    http.StatusMethodNotAllowed,
			Message: methodNotAllowedMessage,
		})

		return
	}

	ans.apiRequeueJob(w, r, false)
})

mux.HandleFunc("/api/v1/jobs/{id}/restart", func(w http.ResponseWriter, r *http.Request) {
	r = requestWithID(r)

	if r.Method != http.MethodPost {
		renderJSON(w, http.StatusMethodNotAllowed, apiError{
			Code:    http.StatusMethodNotAllowed,
			Message: methodNotAllowedMessage,
		})

		return
	}

	ans.apiRequeueJob(w, r, true)
})
```

Handler, ao lado de `apiStopJob`:

```go
func (s *Server) apiRequeueJob(w http.ResponseWriter, r *http.Request, restart bool) {
	id, ok := getIDFromRequest(r)
	if !ok {
		renderJSON(w, http.StatusUnprocessableEntity, apiError{
			Code:    http.StatusUnprocessableEntity,
			Message: "Invalid ID",
		})

		return
	}

	job, err := s.svc.Get(r.Context(), id.String())
	if err != nil {
		renderJSON(w, http.StatusNotFound, apiError{
			Code:    http.StatusNotFound,
			Message: http.StatusText(http.StatusNotFound),
		})

		return
	}

	if job.Status != StatusStopped && job.Status != StatusFailed {
		renderJSON(w, http.StatusConflict, apiError{
			Code:    http.StatusConflict,
			Message: "a busca não está parada",
		})

		return
	}

	if restart {
		if err := s.svc.RemoveCSV(id.String()); err != nil {
			renderJSON(w, http.StatusInternalServerError, apiError{
				Code:    http.StatusInternalServerError,
				Message: err.Error(),
			})

			return
		}
	}

	job.Status = StatusPending

	if err := s.svc.Update(r.Context(), &job); err != nil {
		renderJSON(w, http.StatusInternalServerError, apiError{
			Code:    http.StatusInternalServerError,
			Message: err.Error(),
		})

		return
	}

	w.WriteHeader(http.StatusNoContent)
}
```

`RemoveCSV` roda antes de `Update`. Um erro de apagar responde 500 e deixa o status como estava.

- [ ] **Step 4: Run test to verify it passes**

```powershell
& "$env:LOCALAPPDATA\Programs\Go\bin\go.exe" test ./web -run "TestResume|TestRestart|TestStop" -count=1
```

Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add -- web/service.go web/web.go web/web_test.go
git commit -F commit-msg.txt
```

Mensagem: `Devolver uma busca parada para a fila, com ou sem o CSV.`

Não incluir `web/auth.go`, `login.html` nem `webdata`.

### Task 2: Continuar o CSV e marcar falha de navegador

**Files:**
- Modify: `runner/webrunner/webrunner.go` (`scrapeJob` por volta da linha 158 e `defaultSetupMate` por volta da linha 293)
- Test: `runner/webrunner/webrunner_test.go`

**Interfaces:**
- Consumes: `resume.LoadResultIdentities`, `resume.NewIdentitySet`, `resume.NewCSVAppendWriter`, `runner.CreateSeedJobs`
- Produces:
  - `func openJobResults(path string) (*os.File, *resume.IdentitySet, bool, error)`
  - `setupMate func(context.Context, *os.File, *web.Job, *resume.IdentitySet, bool) (mateRunner, error)`

O `bool` é `writeHeader`: true só quando o arquivo não existe ou tem tamanho zero.

- [ ] **Step 1: Write the failing test**

Acrescentar em `runner/webrunner/webrunner_test.go`. Atualizar os dois `setupMate` já existentes para a assinatura nova; os parâmetros novos podem ser ignorados com `_`.

```go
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
```

Imports novos no teste: `errors`, `os`, `path/filepath`, `strings`, `github.com/gosom/google-maps-scraper/runner/resume`.

- [ ] **Step 2: Run test to verify it fails**

```powershell
& "$env:LOCALAPPDATA\Programs\Go\bin\go.exe" test ./runner/webrunner -run "TestScrapeJobResume|TestScrapeJobBrowser" -count=1
```

Expected: FAIL ao compilar, porque `setupMate` ainda recebe `io.Writer`.

- [ ] **Step 3: Write minimal implementation**

Em `runner/webrunner/webrunner.go`, trocar o campo e acrescentar:

```go
setupMate func(context.Context, *os.File, *web.Job, *resume.IdentitySet, bool) (mateRunner, error)

func openJobResults(path string) (*os.File, *resume.IdentitySet, bool, error) {
	info, err := os.Stat(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, nil, false, err
	}

	if err != nil || info.Size() == 0 {
		file, createErr := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if createErr != nil {
			return nil, nil, false, createErr
		}

		return file, resume.NewIdentitySet(), true, nil
	}

	ids, err := resume.LoadResultIdentities(path, false)
	if err != nil {
		return nil, nil, false, err
	}

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, nil, false, err
	}

	return file, ids, false, nil
}
```

Dentro de `scrapeJob`, no lugar de `os.Create`:

```go
outpath := filepath.Join(w.cfg.DataFolder, job.ID+".csv")

outfile, ids, writeHeader, err := openJobResults(outpath)
if err != nil {
	job.Status = web.StatusFailed
	_ = w.svc.Update(ctx, job)

	return err
}

defer func() {
	_ = outfile.Close()
}()

setupMate := w.setupMate
if setupMate == nil {
	setupMate = defaultSetupMate(w.cfg)
}

mate, err := setupMate(ctx, outfile, job, ids, writeHeader)
```

Trocar `dedup := deduper.New()` por usar `ids` no `runner.CreateSeedJobs` no argumento que hoje é `dedup`. Remover o import de `deduper` se ficar sem uso.

No erro de `mate.Start` que não é `context.DeadlineExceeded` nem `context.Canceled`, antes do `Update`, gravar `job.Status = web.StatusFailed`. Não fazer isso quando o status atual já é `stopped`.

`defaultSetupMate` passa a devolver a assinatura nova. No lugar de `csvwriter.NewCsvWriter`:

```go
func defaultSetupMate(cfg *runner.Config) func(context.Context, *os.File, *web.Job, *resume.IdentitySet, bool) (mateRunner, error) {
	return func(_ context.Context, file *os.File, job *web.Job, ids *resume.IdentitySet, writeHeader bool) (mateRunner, error) {
		// opções de concorrência, stealth e proxy permanecem as que já estão aqui
		csvWriter := resume.NewCSVAppendWriter(csv.NewWriter(file), writeHeader, ids, nil, file.Sync)
		writers := []scrapemate.ResultWriter{csvWriter}
		// o restante de NewConfig e NewScrapeMateApp permanece
	}
}
```

Atualizar as duas funções `setupMate` antigas em `webrunner_test.go` para a assinatura nova.

Remover o import de `csvwriter` se ficar sem uso. Acrescentar `runner/resume`.

- [ ] **Step 4: Run test to verify it passes**

```powershell
& "$env:LOCALAPPDATA\Programs\Go\bin\go.exe" test ./runner/webrunner -count=1
```

Expected: PASS, inclusive `TestScrapeJobMarksOKBeforeClosingMate` e `TestScrapeJobStopDoesNotMarkFinished`.

- [ ] **Step 5: Commit**

```powershell
git add -- runner/webrunner/webrunner.go runner/webrunner/webrunner_test.go
git commit -F commit-msg.txt
```

Mensagem: `Continuar o CSV de uma busca retomada e marcar falha quando o navegador não abre.`

### Task 3: Botões na lista

**Files:**
- Modify: `web/static/js/mazyos.js` (`pendingDelete` por volta da linha 334, `renderJobs` por volta da linha 347, clique em `jobList` por volta da linha 400)
- Test: `web/web_test.go`

**Interfaces:**
- Consumes: `POST /api/v1/jobs/{id}/resume` e `POST /api/v1/jobs/{id}/restart` da Task 1
- Produces: botões `data-resume` e `data-restart` no HTML montado por `renderJobs`

- [ ] **Step 1: Write the failing test**

```go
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
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
& "$env:LOCALAPPDATA\Programs\Go\bin\go.exe" test ./web -run TestJobListScriptOffersResumeAndRestart -count=1
```

Expected: FAIL com `script missing "data-resume"`.

- [ ] **Step 3: Write minimal implementation**

Perto de `var pendingDelete = null`:

```javascript
var pendingRestart = null;
```

Dentro do `map` de `renderJobs`, manter `stop` só para `pending` e `working`. Para `stopped` e `failed`, gerar:

```javascript
var again = (j.Status === 'stopped' || j.Status === 'failed')
    ? '<button type="button" class="job-stop" data-resume="' + j.ID + '">Retomar</button>'
        + '<button type="button" class="job-stop" data-restart="' + j.ID + '">'
        + (pendingRestart === j.ID ? 'Reiniciar?' : 'Reiniciar') + '</button>'
    : '';
```

Colocar `again` no HTML da linha, no mesmo lugar em que `stop` entra hoje. `ok` fica sem os dois.

No clique de `jobList`, antes do bloco de `data-del`:

```javascript
var resume = e.target.closest('[data-resume]');
if (resume) {
    var resumeId = resume.getAttribute('data-resume');
    fetch('/api/v1/jobs/' + resumeId + '/resume', { method: 'POST' }).then(function (r) {
        if (!r.ok) toast('Não foi possível retomar essa busca');
        return loadJobs();
    });
    return;
}
var restart = e.target.closest('[data-restart]');
if (restart) {
    var restartId = restart.getAttribute('data-restart');
    if (pendingRestart !== restartId) {
        pendingRestart = restartId;
        renderJobs();
        setTimeout(function () {
            if (pendingRestart === restartId) {
                pendingRestart = null;
                renderJobs();
            }
        }, 3000);
        return;
    }
    pendingRestart = null;
    fetch('/api/v1/jobs/' + restartId + '/restart', { method: 'POST' }).then(function (r) {
        if (!r.ok) toast('Não foi possível reiniciar essa busca');
        return loadJobs();
    }).then(function () {
        if (state.selected && state.selected.ID === restartId) loadPlaces(false);
    });
    return;
}
```

Reusar a classe `.job-stop`. Não criar cor nova.

- [ ] **Step 4: Run test to verify it passes**

```powershell
& "$env:LOCALAPPDATA\Programs\Go\bin\go.exe" test ./web -run "TestJobListScriptOffersResumeAndRestart|TestResume|TestRestart" -count=1
```

Expected: PASS.

A interface está em `go:embed`. Para ver o botão, gerar de novo o executável local e reabrir pelo atalho, com a janela antiga fechada:

```powershell
& "$env:LOCALAPPDATA\Programs\Go\bin\go.exe" build -o ifv-search.exe .
```

Uma busca interrompida mostra **Retomar** e **Reiniciar**. O segundo clique em **Reiniciar** é o que apaga.

- [ ] **Step 5: Commit**

```powershell
git add -- web/static/js/mazyos.js web/web_test.go
git commit -F commit-msg.txt
```

Mensagem: `Mostrar Retomar e Reiniciar numa busca parada ou que falhou.`

### Task 4: Publicar no site e no GitHub

**Files:**
- Modify: nenhum arquivo de código além dos commits das tasks 1 a 3
- Release: `IFV-Search-windows.zip` na tag `v1.2.0`

**Interfaces:**
- Consumes: o programa com as tasks 1 a 3 compilando, inclusive os arquivos de senha que já estão neste computador e ainda não estão no Git
- Produces: `search.ifvhub.com` e o ZIP `v1.2.0` com o mesmo programa, senha incluída

O binário do site precisa continuar pedindo senha. Compilar a partir desta pasta, que tem `web/auth.go`. Não commitar `web/auth.go`, `login.html`, `senha.json` nem `webdata`.

- [ ] **Step 1: Run the focused tests once more**

```powershell
& "$env:LOCALAPPDATA\Programs\Go\bin\go.exe" test ./web -run "TestResume|TestRestart|TestStop|TestJobListScript" -count=1
& "$env:LOCALAPPDATA\Programs\Go\bin\go.exe" test ./runner/webrunner -count=1
```

Expected: PASS.

- [ ] **Step 2: Build the Linux binary and replace the server program**

Na pasta `IFV-Search-cursor`, com a pasta `webdata` do servidor intocada:

```powershell
$env:GOOS = "linux"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"
& "$env:LOCALAPPDATA\Programs\Go\bin\go.exe" build -ldflags "-s -w" -o "$env:TEMP\ifv-search-linux" .
Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED
scp -i "$env:USERPROFILE\.ssh\ifv_vps" -o BatchMode=yes "$env:TEMP\ifv-search-linux" root@189.11.183.134:/root/ifv-search.new
ssh -i "$env:USERPROFILE\.ssh\ifv_vps" -o BatchMode=yes root@189.11.183.134 "systemctl stop ifv-search"
```

No servidor, um comando por vez, sem redirecionar a saída do ssh:

```text
cp /root/ifv-search.new /opt/ifv-search/ifv-search
chmod 700 /opt/ifv-search/ifv-search
systemctl start ifv-search
systemctl is-active ifv-search
```

Expected: `active`. A pasta `/opt/ifv-search/webdata` não é apagada. As quatro buscas de hospital continuam lá, interrompidas, agora com **Retomar**.

- [ ] **Step 3: Build the Windows ZIP and publish Release v1.2.0**

```powershell
& "$env:LOCALAPPDATA\Programs\Go\bin\go.exe" build -ldflags "-s -w" -o ifv-search.exe .
```

O ZIP contém `ifv-search.exe` e `Abrir IFV Search.cmd`, com o nome `IFV-Search-windows.zip`.

Publicar a tag `v1.2.0` no GitHub `ifvpsicologia-maker/IFV-Search` com esse ZIP. O código enviado ao Git é só o das tasks 1 a 3. O ZIP, por ser compilado nesta pasta, também abre a tela de senha na primeira vez, igual ao site.

- [ ] **Step 4: Check the live page**

Abrir `https://search.ifvhub.com`, entrar, e confirmar que uma busca **Interrompida** mostra **Retomar** e **Reiniciar**. Não disparar as quatro buscas de hospital juntas. Uma retomada de cada vez.
