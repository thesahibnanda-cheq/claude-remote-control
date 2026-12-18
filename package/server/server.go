package httpServer

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/yuin/goldmark"

	providerService "github.com/thesahibnanda-cheq/claude-remote-control/package/services/provider"
	receiverService "github.com/thesahibnanda-cheq/claude-remote-control/package/services/receiver"
	transcribeService "github.com/thesahibnanda-cheq/claude-remote-control/package/services/transcribe"
)

const (
	_cookieName    = "claude_remote_session"
	_secretBytes   = 32
	_contentPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
)

//go:embed web
var _webFiles embed.FS

var _assetTypes = map[string]string{
	"app.js":         "text/javascript; charset=utf-8",
	"mic.js":         "text/javascript; charset=utf-8",
	"recorder.js":    "text/javascript; charset=utf-8",
	"wav.js":         "text/javascript; charset=utf-8",
	"wav-worklet.js": "text/javascript; charset=utf-8",
	"style.css":      "text/css; charset=utf-8",
}

type Config struct {
	Provider providerService.Service
	Receiver receiverService.Service
	Key      string
	Port     int
}

type Server struct {
	provider   providerService.Service
	receiver   receiverService.Service
	key        string
	cookie     string
	port       int
	publicHost atomic.Value
	markdown   goldmark.Markdown

	transcriberMu sync.RWMutex
	transcriber   transcribeService.Service
}

func NewSecret() (string, error) {
	secret := make([]byte, _secretBytes)
	if _, err := rand.Read(secret); err != nil {
		return "", fmt.Errorf("create secret: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(secret), nil
}

func New(config Config) (*Server, error) {
	if config.Key == "" {
		return nil, errors.New("a login key is required")
	}
	cookie, err := NewSecret()
	if err != nil {
		return nil, err
	}
	server := &Server{
		provider: config.Provider,
		receiver: config.Receiver,
		key:      config.Key,
		cookie:   cookie,
		port:     config.Port,
		markdown: newMarkdown(),
	}
	server.publicHost.Store("")
	return server, nil
}

func (s *Server) SetPublicHost(host string) {
	s.publicHost.Store(host)
}

func (s *Server) SetTranscriber(transcriber transcribeService.Service) {
	s.transcriberMu.Lock()
	defer s.transcriberMu.Unlock()
	s.transcriber = transcriber
}

func (s *Server) transcriberOrNil() transcribeService.Service {
	s.transcriberMu.RLock()
	defer s.transcriberMu.RUnlock()
	return s.transcriber
}

func (s *Server) Handler() http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("GET /api/sessions", s.listSessions)
	api.HandleFunc("GET /api/sessions/{id}/chat", s.getChat)
	api.HandleFunc("GET /api/sessions/{id}/reply", s.getReply)
	api.HandleFunc("GET /api/sessions/{id}/question", s.getQuestion)
	api.HandleFunc("POST /api/sessions/{id}/open", s.openSession)
	api.HandleFunc("POST /api/sessions/{id}/prompts", s.sendPrompt)
	api.HandleFunc("POST /api/sessions/{id}/answer", s.answerQuestion)
	api.HandleFunc("GET /api/features", s.getFeatures)
	api.HandleFunc("POST "+_transcriptionsPath, s.transcribe)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.servePage)
	mux.HandleFunc("GET /{id}", s.servePage)
	mux.HandleFunc("GET /assets/{name}", s.serveAsset)
	mux.HandleFunc("POST /api/login", s.login)
	mux.Handle("/api/", s.requireLogin(api))
	return s.protect(mux)
}

func (s *Server) protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers := w.Header()
		headers.Set("Content-Security-Policy", _contentPolicy)
		headers.Set("Referrer-Policy", "no-referrer")
		headers.Set("X-Content-Type-Options", "nosniff")
		headers.Set("X-Robots-Tag", "noindex")
		headers.Set("Cache-Control", "no-store")

		origins := s.allowedOrigins()
		origin, isKnownHost := origins[strings.ToLower(r.Host)]
		if !isKnownHost {
			writeError(w, http.StatusForbidden, "forbidden", "This address is not allowed.")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if r.Header.Get("Origin") != origin {
				writeError(w, http.StatusForbidden, "forbidden", "This request came from another website.")
				return
			}
			if contentType, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";"); strings.TrimSpace(contentType) != acceptedType(r.URL.Path) {
				writeError(w, http.StatusUnsupportedMediaType, "invalid", "This type of request body is not accepted here.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) allowedOrigins() map[string]string {
	origins := make(map[string]string)
	for _, name := range []string{"localhost", "127.0.0.1"} {
		host := fmt.Sprintf("%s:%d", name, s.port)
		origins[host] = "http://" + host
	}
	if host, _ := s.publicHost.Load().(string); host != "" {
		origins[host] = "https://" + host
	}
	return origins
}

func (s *Server) requireLogin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(_cookieName)
		if err != nil || !isSameSecret(cookie.Value, s.cookie) {
			writeError(w, http.StatusUnauthorized, "login_required", "Open the link copied on your Mac.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	body, ok := readBody[loginBody](w, r)
	if !ok {
		return
	}
	if !isSameSecret(body.Key, s.key) {
		writeError(w, http.StatusUnauthorized, "login_required", "This link is no longer valid. Open the newest link from your Mac.")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: _cookieName, Value: s.cookie, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, struct{}{})
}

func isSameSecret(given, expected string) bool {
	givenHash, expectedHash := sha256.Sum256([]byte(given)), sha256.Sum256([]byte(expected))
	return subtle.ConstantTimeCompare(givenHash[:], expectedHash[:]) == 1
}

func (s *Server) servePage(w http.ResponseWriter, _ *http.Request) {
	serveFile(w, "index.html", "text/html; charset=utf-8")
}

func (s *Server) serveAsset(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	contentType, exists := _assetTypes[name]
	if !exists {
		http.NotFound(w, r)
		return
	}
	serveFile(w, name, contentType)
}

func serveFile(w http.ResponseWriter, name, contentType string) {
	content, err := _webFiles.ReadFile("web/" + name)
	if err != nil {
		log.Printf("read page file: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", contentType)
	_, _ = w.Write(content)
}

func (s *Server) render(text string) string {
	var output bytes.Buffer
	if err := s.markdown.Convert([]byte(text), &output); err != nil {
		log.Printf("render message: %v", err)
		return ""
	}
	return output.String()
}
