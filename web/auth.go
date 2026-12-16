package web

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

const (
	sessionCookie = "ifv_session"
	sessionDays   = 14
	minSenhaRunes = 8
	authFailLimit = 8
	authLockFor   = time.Minute
	senhaFileName = "senha.json"
)

type senhaRecord struct {
	Hash   string `json:"hash"`
	Secret []byte `json:"secret"`
}

type gatePage struct {
	Create bool
	Error  string
}

func (s *Server) authPath() string {
	return filepath.Join(s.svc.dataFolder, senhaFileName)
}

func (s *Server) readSenha() (senhaRecord, bool) {
	s.authMu.Lock()
	defer s.authMu.Unlock()

	if !s.authCached {
		s.authCached = true

		raw, err := os.ReadFile(s.authPath())
		if err == nil {
			var rec senhaRecord
			if json.Unmarshal(raw, &rec) == nil && rec.Hash != "" && len(rec.Secret) > 0 {
				s.authRec = rec
			}
		}
	}

	if s.authRec.Hash == "" {
		return senhaRecord{}, false
	}

	return s.authRec, true
}

func (s *Server) writeSenha(rec senhaRecord) error {
	if err := os.MkdirAll(s.svc.dataFolder, 0o700); err != nil {
		return err
	}

	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}

	if err := os.WriteFile(s.authPath(), raw, 0o600); err != nil {
		return err
	}

	s.authMu.Lock()
	s.authCached = true
	s.authRec = rec
	s.authFails = 0
	s.authLockedUntil = time.Time{}
	s.authMu.Unlock()

	return nil
}

func (s *Server) authLocked() bool {
	s.authMu.Lock()
	defer s.authMu.Unlock()

	return time.Now().Before(s.authLockedUntil)
}

func (s *Server) noteAuthFail() {
	s.authMu.Lock()
	defer s.authMu.Unlock()

	s.authFails++
	if s.authFails >= authFailLimit {
		s.authLockedUntil = time.Now().Add(authLockFor)
		s.authFails = 0
	}
}

func (s *Server) noteAuthOK() {
	s.authMu.Lock()
	defer s.authMu.Unlock()

	s.authFails = 0
	s.authLockedUntil = time.Time{}
}

func (s *Server) gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if path == "/entrar" || path == "/criar-senha" || path == "/sair" || strings.HasPrefix(path, "/static/") {
			next.ServeHTTP(w, r)

			return
		}

		if s.sessionOK(r) {
			next.ServeHTTP(w, r)

			return
		}

		if strings.HasPrefix(path, "/api/") {
			renderJSON(w, http.StatusUnauthorized, apiError{
				Code:    http.StatusUnauthorized,
				Message: "é preciso entrar",
			})

			return
		}

		if r.Method != http.MethodGet {
			http.Error(w, "é preciso entrar", http.StatusUnauthorized)

			return
		}

		if _, ok := s.readSenha(); !ok {
			if !requestIsLocal(r) {
				http.Error(w, "A senha do Instituto ainda não foi criada.", http.StatusForbidden)

				return
			}

			http.Redirect(w, r, "/criar-senha", http.StatusSeeOther)

			return
		}

		http.Redirect(w, r, "/entrar", http.StatusSeeOther)
	})
}

func (s *Server) entrar(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.readSenha(); !ok {
		if !requestIsLocal(r) {
			http.Error(w, "A senha do Instituto ainda não foi criada.", http.StatusForbidden)

			return
		}

		http.Redirect(w, r, "/criar-senha", http.StatusSeeOther)

		return
	}

	switch r.Method {
	case http.MethodGet:
		s.renderGate(w, gatePage{}, http.StatusOK)
	case http.MethodPost:
		s.entrarPost(w, r)
	default:
		http.Error(w, methodNotAllowedMessage, http.StatusMethodNotAllowed)
	}
}

func (s *Server) entrarPost(w http.ResponseWriter, r *http.Request) {
	if s.authLocked() {
		s.renderGate(w, gatePage{Error: "Muitas tentativas. Espere um minuto e tente de novo."}, http.StatusTooManyRequests)

		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)

		return
	}

	rec, ok := s.readSenha()
	if !ok || bcrypt.CompareHashAndPassword([]byte(rec.Hash), []byte(r.Form.Get("senha"))) != nil {
		s.noteAuthFail()
		s.renderGate(w, gatePage{Error: "Senha incorreta."}, http.StatusUnauthorized)

		return
	}

	s.noteAuthOK()
	s.issueSession(w, r, rec.Secret)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) criarSenha(w http.ResponseWriter, r *http.Request) {
	if !requestIsLocal(r) {
		http.Error(w, "A senha só pode ser criada neste computador.", http.StatusForbidden)

		return
	}

	if _, ok := s.readSenha(); ok {
		http.Redirect(w, r, "/entrar", http.StatusSeeOther)

		return
	}

	switch r.Method {
	case http.MethodGet:
		s.renderGate(w, gatePage{Create: true}, http.StatusOK)
	case http.MethodPost:
		s.criarSenhaPost(w, r)
	default:
		http.Error(w, methodNotAllowedMessage, http.StatusMethodNotAllowed)
	}
}

func (s *Server) criarSenhaPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)

		return
	}

	senha := strings.TrimSpace(r.Form.Get("senha"))
	if utf8.RuneCountInString(senha) < minSenhaRunes {
		s.renderGate(w, gatePage{Create: true, Error: "Use pelo menos 8 caracteres."}, http.StatusUnprocessableEntity)

		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(senha), bcrypt.DefaultCost)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)

		return
	}

	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)

		return
	}

	rec := senhaRecord{Hash: string(hash), Secret: secret}
	if err := s.writeSenha(rec); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)

		return
	}

	s.issueSession(w, r, rec.Secret)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) sair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, methodNotAllowedMessage, http.StatusMethodNotAllowed)

		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/entrar", http.StatusSeeOther)
}

func (s *Server) renderGate(w http.ResponseWriter, page gatePage, code int) {
	tmpl, ok := s.tmpl["static/templates/login.html"]
	if !ok {
		http.Error(w, "missing tpl", http.StatusInternalServerError)

		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)

	_ = tmpl.Execute(w, page)
}

func (s *Server) issueSession(w http.ResponseWriter, r *http.Request, secret []byte) {
	exp := time.Now().Add(sessionDays * 24 * time.Hour).Unix()
	payload := strconv.FormatInt(exp, 10)
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(payload))

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    payload + "." + hex.EncodeToString(mac.Sum(nil)),
		Path:     "/",
		Expires:  time.Unix(exp, 0),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
}

func (s *Server) sessionOK(r *http.Request) bool {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return false
	}

	payload, sigHex, ok := strings.Cut(c.Value, ".")
	if !ok {
		return false
	}

	exp, err := strconv.ParseInt(payload, 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}

	rec, ok := s.readSenha()
	if !ok {
		return false
	}

	got, err := hex.DecodeString(sigHex)
	if err != nil {
		return false
	}

	mac := hmac.New(sha256.New, rec.Secret)
	_, _ = mac.Write([]byte(payload))

	return hmac.Equal(mac.Sum(nil), got)
}

func requestIsLocal(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}

	ip := net.ParseIP(host)

	return ip != nil && ip.IsLoopback()
}
