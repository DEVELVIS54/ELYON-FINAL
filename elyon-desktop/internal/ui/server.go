package ui

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"elyon/internal/config"
)

const (
	tokenBytes   = 32
	maxBodyBytes = 64 << 10
	// EventsWait est la duree maximale d'une requete d'attente /v1/events.
	EventsWait = 25 * time.Second
)

// Server est l'API de controle locale. Il n'ecoute que sur 127.0.0.1.
type Server struct {
	backend Backend
	hub     *Hub
	token   string
	ln      net.Listener
	http    *http.Server
	done    chan struct{}
}

// Listen ouvre l'API sur 127.0.0.1 avec un port choisi par le systeme et un
// jeton aleatoire neuf.
func Listen(b Backend, hub *Hub) (*Server, error) {
	if b == nil || hub == nil {
		return nil, errors.New("ui: backend et hub obligatoires")
	}
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Server{
		backend: b,
		hub:     hub,
		token:   base64.RawURLEncoding.EncodeToString(raw),
		ln:      ln,
		done:    make(chan struct{}),
	}
	s.http = &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      EventsWait + 10*time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          nil,
	}
	return s, nil
}

// Addr renvoie l'adresse d'ecoute (127.0.0.1:port).
func (s *Server) Addr() string { return s.ln.Addr().String() }

// Token renvoie le jeton a presenter dans l'en-tete Authorization.
func (s *Server) Token() string { return s.token }

// Serve traite les requetes jusqu'a Close.
func (s *Server) Serve() error {
	err := s.http.Serve(s.ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Close arrete l'API et libere les requetes en attente.
func (s *Server) Close() error {
	select {
	case <-s.done:
	default:
		close(s.done)
	}
	return s.http.Close()
}

// Handler renvoie le routeur, avec les controles d'acces.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	p := "/" + APIVersion
	mux.HandleFunc("GET "+p+"/state", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.backend.State())
	})
	mux.HandleFunc("GET "+p+"/events", s.events)
	mux.HandleFunc("GET "+p+"/history", func(w http.ResponseWriter, r *http.Request) {
		h := s.backend.History()
		if h == nil {
			h = []HistoryItem{}
		}
		writeJSON(w, http.StatusOK, h)
	})
	mux.HandleFunc("DELETE "+p+"/history", func(w http.ResponseWriter, r *http.Request) {
		s.backend.ClearHistory()
		s.hub.Changed()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST "+p+"/history/{id}/use", func(w http.ResponseWriter, r *http.Request) {
		s.reply(w, s.backend.UseHistory(r.PathValue("id")))
	})
	mux.HandleFunc("DELETE "+p+"/history/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.reply(w, s.backend.DeleteHistory(r.PathValue("id")))
	})
	mux.HandleFunc("POST "+p+"/pause", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Paused *bool `json:"paused"`
		}
		if !readJSON(w, r, &body) {
			return
		}
		if body.Paused == nil {
			writeError(w, http.StatusBadRequest, "champ paused manquant")
			return
		}
		s.backend.SetPaused(*body.Paused)
		s.hub.Changed()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET "+p+"/pairing", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.backend.CurrentPairing())
	})
	mux.HandleFunc("POST "+p+"/pairing", func(w http.ResponseWriter, r *http.Request) {
		pr, err := s.backend.StartPairing()
		if err != nil {
			s.reply(w, err)
			return
		}
		s.hub.Changed()
		writeJSON(w, http.StatusOK, pr)
	})
	mux.HandleFunc("DELETE "+p+"/pairing", func(w http.ResponseWriter, r *http.Request) {
		s.backend.CancelPairing()
		s.hub.Changed()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET "+p+"/settings", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.backend.Settings())
	})
	mux.HandleFunc("PUT "+p+"/settings", func(w http.ResponseWriter, r *http.Request) {
		data, ok := readBody(w, r)
		if !ok {
			return
		}
		// Lecture stricte : champs inconnus et valeurs invalides refuses.
		set, err := config.Parse(data)
		if err != nil {
			var ve *config.ValidationError
			if errors.As(err, &ve) {
				writeJSON(w, http.StatusBadRequest, map[string]any{
					"error": "Parametres invalides", "problems": ve.Problems,
				})
				return
			}
			writeError(w, http.StatusBadRequest, "Parametres illisibles")
			return
		}
		res, err := s.backend.SaveSettings(set)
		if err != nil {
			s.reply(w, err)
			return
		}
		s.hub.Changed()
		writeJSON(w, http.StatusOK, res)
	})
	mux.HandleFunc("POST "+p+"/files/send", func(w http.ResponseWriter, r *http.Request) {
		s.reply(w, s.backend.SendFile())
	})
	mux.HandleFunc("DELETE "+p+"/peers", func(w http.ResponseWriter, r *http.Request) {
		s.reply(w, s.backend.Unpair(""))
	})
	mux.HandleFunc("DELETE "+p+"/peers/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if id == "" {
			writeError(w, http.StatusBadRequest, "identifiant manquant")
			return
		}
		s.reply(w, s.backend.Unpair(id))
	})
	mux.HandleFunc("POST "+p+"/quit", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
		go s.backend.Quit()
	})
	return s.guard(mux)
}

// guard applique les controles d'acces a toutes les requetes :
//   - Host exact (127.0.0.1:port) : bloque le detournement DNS ;
//   - aucune requete de navigateur (en-tete Origin ou Sec-Fetch-Site) ;
//   - jeton compare en temps constant.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if s.ln != nil && r.Host != s.ln.Addr().String() {
			writeError(w, http.StatusForbidden, "acces refuse")
			return
		}
		if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" {
			writeError(w, http.StatusForbidden, "acces refuse")
			return
		}
		auth := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if !strings.HasPrefix(auth, prefix) ||
			subtle.ConstantTimeCompare([]byte(auth[len(prefix):]), []byte(s.token)) != 1 {
			writeError(w, http.StatusUnauthorized, "jeton invalide")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	var since uint64
	if v := r.URL.Query().Get("since"); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "since invalide")
			return
		}
		since = n
	}
	done := make(chan struct{})
	ctx := r.Context()
	go func() {
		select {
		case <-ctx.Done():
		case <-s.done:
		}
		close(done)
	}()
	v := s.hub.Wait(since, EventsWait, done)
	writeJSON(w, http.StatusOK, map[string]uint64{"version": v})
}

// reply traduit une erreur du backend en reponse HTTP.
func (s *Server) reply(w http.ResponseWriter, err error) {
	var ue *UserError
	switch {
	case err == nil:
		s.hub.Changed()
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, "Element introuvable")
	case errors.As(err, &ue):
		writeError(w, http.StatusConflict, ue.Msg)
	default:
		writeError(w, http.StatusInternalServerError, "Action impossible")
	}
}

func readBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		writeError(w, http.StatusUnsupportedMediaType, "JSON attendu")
		return nil, false
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "requete trop volumineuse")
		return nil, false
	}
	return data, true
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	data, ok := readBody(w, r)
	if !ok {
		return false
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "JSON invalide")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
