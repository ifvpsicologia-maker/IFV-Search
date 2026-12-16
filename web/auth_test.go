package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func openSession(t *testing.T, srv *Server) *http.Cookie {
	t.Helper()

	req := httptest.NewRequest(http.MethodPost, "/criar-senha", strings.NewReader("senha=instituto-teste"))
	req.RemoteAddr = "127.0.0.1:9"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("criar senha: %d %s", rec.Code, rec.Body.String())
	}

	for _, c := range rec.Result().Cookies() {
		if c.Name == "ifv_session" {
			return c
		}
	}

	t.Fatal("sessão não foi gravada")

	return nil
}

func TestHomeWithoutSessionDoesNotShowSearches(t *testing.T) {
	srv := newTestServer(t, t.TempDir())

	req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	req.RemoteAddr = "127.0.0.1:1234"
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)

	body := rec.Body.String()
	if strings.Contains(body, "Buscar empresas") {
		t.Fatal("a tela de buscas abriu sem senha")
	}

	if rec.Code != http.StatusSeeOther && !strings.Contains(strings.ToLower(body), "senha") {
		t.Fatalf("status %d, body sem senha:\n%s", rec.Code, body)
	}
}

func TestRightPasswordOpensTheSearches(t *testing.T) {
	srv := newTestServer(t, t.TempDir())
	req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	req.AddCookie(openSession(t, srv))
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Buscar empresas") {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
}

func TestWrongPasswordStaysOut(t *testing.T) {
	srv := newTestServer(t, t.TempDir())
	_ = openSession(t, srv)

	req := httptest.NewRequest(http.MethodPost, "/entrar", strings.NewReader("senha=errada-demais"))
	req.RemoteAddr = "192.0.2.1:9"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}

	if strings.Contains(rec.Body.String(), "Buscar empresas") || !strings.Contains(rec.Body.String(), "Senha incorreta") {
		t.Fatalf("body %s", rec.Body.String())
	}
}

func TestMarksWithoutSessionStayClosed(t *testing.T) {
	srv := newTestServerWithRepo(t, &markMemory{})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/marks", http.NoBody)
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
}

func TestPasswordCannotBeCreatedFromOutside(t *testing.T) {
	srv := newTestServer(t, t.TempDir())
	req := httptest.NewRequest(http.MethodGet, "/criar-senha", http.NoBody)
	req.RemoteAddr = "203.0.113.8:443"
	rec := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}

	if strings.Contains(rec.Body.String(), "Guardar senha") {
		t.Fatal("formulário de criar senha apareceu fora do computador")
	}
}
