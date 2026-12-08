package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MonkeyCodeUnama/mare-alerta-backend-go/internal/auth"
	"github.com/MonkeyCodeUnama/mare-alerta-backend-go/internal/platform/config"
	"github.com/MonkeyCodeUnama/mare-alerta-backend-go/internal/whatsapp"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Server struct {
	db       *pgxpool.Pool
	auth     *auth.Service
	cfg      config.Config
	limitMu  sync.Mutex
	limits   map[string]rateBucket
	whatsApp *whatsapp.Client
}

type rateBucket struct {
	tokens  float64
	updated time.Time
}

type Handler struct {
	http.Handler
	whatsApp *whatsapp.Client
}

func (h *Handler) Close() {
	if h.whatsApp != nil {
		h.whatsApp.Close()
	}
}

func New(db *pgxpool.Pool, cfg config.Config) (*Handler, error) {
	authService, err := auth.NewService(db, cfg.JWTKey, cfg.JWTExpiryMS, cfg.RefreshMS)
	if err != nil {
		return nil, err
	}
	if err := authService.BootstrapAdmin(context.Background(), cfg.AdminEmail, cfg.AdminPass); err != nil {
		return nil, err
	}
	var waClient *whatsapp.Client
	if db != nil {
		waClient, err = whatsapp.New(context.Background(), db, cfg.DatabaseURL)
		if err != nil {
			return nil, err
		}
	}
	s := &Server{db: db, auth: authService, cfg: cfg, limits: make(map[string]rateBucket), whatsApp: waClient}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.home)
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("GET /health/ready", s.ready)
	mux.HandleFunc("GET /v3/api-docs", s.openapiJSON)
	mux.HandleFunc("GET /openapi.yaml", s.openapi)
	mux.HandleFunc("GET /swagger-ui", s.swaggerUI)
	mux.HandleFunc("GET /swagger-ui/", s.swaggerUI)
	mux.HandleFunc("POST /auth/login", s.login)
	mux.HandleFunc("POST /auth/registro", s.register)
	mux.HandleFunc("POST /auth/refresh", s.refresh)
	mux.HandleFunc("GET /auth/verificar-email", s.verifyEmail)
	mux.HandleFunc("GET /auth/me", s.me)
	mux.HandleFunc("POST /checklists", s.createChecklist)
	mux.HandleFunc("POST /checklists/registrar", s.createChecklist)
	mux.HandleFunc("GET /checklists", s.listChecklist)
	mux.HandleFunc("GET /checklists/listar", s.listChecklist)
	mux.HandleFunc("GET /checklists/resumo", s.checklistSummary)
	mux.HandleFunc("GET /checklists/{id}", s.getChecklist)
	mux.HandleFunc("PUT /checklists/{id}", s.updateChecklist)
	mux.HandleFunc("PATCH /checklists/{id}/toggle", s.toggleChecklist)
	mux.HandleFunc("PATCH /checklists/{id}/concluir", s.completeChecklist)
	mux.HandleFunc("POST /checklists/gerar-padrao", s.generateChecklist)
	mux.HandleFunc("DELETE /checklists/{id}", s.deleteChecklist)
	for _, prefix := range []string{"/itemcritico", "/itens-criticos"} {
		mux.HandleFunc("POST "+prefix, s.createCriticalItem)
		mux.HandleFunc("POST "+prefix+"/registrar", s.createCriticalItem)
		mux.HandleFunc("GET "+prefix, s.listCriticalItems)
		mux.HandleFunc("GET "+prefix+"/listar", s.listCriticalItems)
		mux.HandleFunc("GET "+prefix+"/{id}", s.getCriticalItem)
		mux.HandleFunc("PUT "+prefix+"/{id}", s.updateCriticalItem)
		mux.HandleFunc("DELETE "+prefix+"/{id}", s.deleteCriticalItem)
	}
	for _, prefix := range []string{"/estabelecimento", "/estabelecimentos"} {
		mux.HandleFunc("GET "+prefix, s.listEstablishments)
		mux.HandleFunc("GET "+prefix+"/me", s.myEstablishment)
		mux.HandleFunc("GET "+prefix+"/{id}", s.getEstablishment)
		mux.HandleFunc("PUT "+prefix+"/{id}", s.updateEstablishment)
	}
	mux.HandleFunc("GET /telemetria/dashboard", s.telemetryDashboard)
	mux.HandleFunc("GET /telemetria/grafico", s.telemetryChart)
	mux.HandleFunc("POST /telemetria/sincronizar", s.syncTelemetry)
	mux.HandleFunc("GET /telemetria/historico", s.telemetryHistory)
	mux.HandleFunc("GET /painel/resumo", s.panelSummary)
	mux.HandleFunc("GET /risco/atual", s.riskCurrent)
	mux.HandleFunc("GET /risco/bairros", s.riskNeighborhoods)
	mux.HandleFunc("GET /alertas", s.listAlerts)
	mux.HandleFunc("POST /alertas", s.createAlert)
	mux.HandleFunc("POST /alertas/bairro", s.createNeighborhoodAlerts)
	mux.HandleFunc("GET /alertas/{id}", s.getAlert)
	mux.HandleFunc("GET /alertas/{id}/envios-whatsapp", s.alertWhatsAppSends)
	mux.HandleFunc("POST /ocorrencias", s.createOccurrence)
	mux.HandleFunc("GET /ocorrencias", s.listOccurrences)
	mux.HandleFunc("GET /ocorrencias/protocolo/{protocolo}", s.getOccurrenceByProtocol)
	mux.HandleFunc("GET /ocorrencias/{id}", s.getOccurrence)
	mux.HandleFunc("POST /ocorrencias/{ocorrenciaId}/fotos", s.uploadOccurrencePhoto)
	mux.HandleFunc("GET /ocorrencias/{ocorrenciaId}/fotos/{fotoId}", s.getOccurrencePhoto)
	mux.HandleFunc("GET /uploads/{path...}", s.serveUpload)
	mux.HandleFunc("GET /admin/whatsapp/status", s.whatsappStatus)
	mux.HandleFunc("GET /admin/whatsapp/configuracao", s.whatsappStatus)
	mux.HandleFunc("GET /admin/whatsapp/qr", s.whatsappQR)
	mux.HandleFunc("GET /admin/whatsapp/history", s.whatsappHistory)
	mux.HandleFunc("GET /admin/whatsapp/envios", s.whatsappHistory)
	mux.HandleFunc("POST /admin/whatsapp/connect", s.whatsappConnect)
	mux.HandleFunc("POST /admin/whatsapp/reconnect", s.whatsappReconnect)
	mux.HandleFunc("POST /admin/whatsapp/disconnect", s.whatsappDisconnect)
	mux.HandleFunc("POST /admin/whatsapp/test", s.whatsappTest)
	mux.HandleFunc("PATCH /admin/whatsapp/settings", s.whatsappSettings)
	return &Handler{Handler: s.middleware(mux), whatsApp: waClient}, nil
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, "/swagger-ui/", http.StatusFound)
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "UP"})
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.Ping(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "DOWN", "database": "unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "UP", "database": "UP"})
}

func (s *Server) openapi(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	_, _ = w.Write(completeOpenAPIYAML())
}

func (s *Server) swaggerUI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(`<!doctype html><html><head><title>Maré Alerta API</title><link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5/swagger-ui.css"></head><body><div id="swagger-ui"></div><script src="https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js"></script><script>SwaggerUIBundle({url:"/v3/api-docs",dom_id:"#swagger-ui"})</script></body></html>`))
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
		Senha string `json:"senha"`
	}
	if !decodeJSON(w, r, &req) || strings.TrimSpace(req.Email) == "" || req.Senha == "" {
		writeError(w, r, http.StatusBadRequest, "Verifique os campos preenchidos e tente novamente.")
		return
	}
	response, err := s.auth.Login(r.Context(), req.Email, req.Senha)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var req auth.RegisterRequest
	if !decodeJSON(w, r, &req) {
		writeError(w, r, http.StatusBadRequest, "Verifique os campos preenchidos e tente novamente.")
		return
	}
	if strings.TrimSpace(req.Email) == "" || !strings.Contains(req.Email, "@") ||
		len(req.Senha) < 8 || strings.TrimSpace(req.Estabelecimento.Nome) == "" ||
		strings.TrimSpace(req.Estabelecimento.Bairro) == "" {
		writeError(w, r, http.StatusBadRequest, "Verifique os campos preenchidos e tente novamente.")
		return
	}
	response, err := s.auth.Register(r.Context(), req)
	if errors.Is(err, auth.ErrConflict) {
		writeError(w, r, http.StatusConflict, auth.ErrConflict.Error())
		return
	}
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível concluir o cadastro.")
		return
	}
	writeJSON(w, http.StatusCreated, response)
}

func (s *Server) refresh(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refreshToken"`
	}
	if !decodeJSON(w, r, &req) || req.RefreshToken == "" {
		writeError(w, r, http.StatusBadRequest, "O refresh token é obrigatório")
		return
	}
	response, err := s.auth.Refresh(r.Context(), req.RefreshToken)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) verifyEmail(w http.ResponseWriter, r *http.Request) {
	available, err := s.auth.EmailAvailable(r.Context(), r.URL.Query().Get("email"))
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível verificar o e-mail.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"disponivel": available})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(userContextKey{}).(auth.User)
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "Unauthorized")
		return
	}
	s.writeEstablishment(w, r, user.EstabelecimentoID, http.StatusOK)
}

type userContextKey struct{}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && allowedOrigin(origin, s.cfg) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if !s.allowRequest(r) {
			w.Header().Set("Retry-After", strconv.Itoa(s.cfg.RateSeconds))
			writeError(w, r, http.StatusTooManyRequests, "Limite de requisições excedido. Tente novamente em instantes.")
			return
		}
		if requiresAdmin(r) || requiresAuth(r) {
			token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if token == "" || token == r.Header.Get("Authorization") {
				writeError(w, r, http.StatusUnauthorized, "Unauthorized")
				return
			}
			user, err := s.auth.UserFromToken(r.Context(), token)
			if err != nil {
				writeError(w, r, http.StatusUnauthorized, "Unauthorized")
				return
			}
			if requiresAdmin(r) && user.Role != "ADMIN" {
				writeError(w, r, http.StatusUnauthorized, "Unauthorized")
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), userContextKey{}, user))
		} else if strings.HasPrefix(r.URL.Path, "/alertas") && strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if user, err := s.auth.UserFromToken(r.Context(), token); err == nil {
				r = r.WithContext(context.WithValue(r.Context(), userContextKey{}, user))
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) allowRequest(r *http.Request) bool {
	path := r.URL.Path
	if strings.HasPrefix(path, "/swagger-ui") || path == "/openapi.yaml" || strings.HasPrefix(path, "/uploads/") {
		return true
	}
	client := r.Header.Get("X-Forwarded-For")
	if client != "" {
		client = strings.TrimSpace(strings.Split(client, ",")[0])
	} else {
		client = r.RemoteAddr
	}
	authWrite := r.Method == http.MethodPost && (path == "/auth/login" || path == "/auth/registro")
	capacity, refill, seconds := float64(s.cfg.RateCapacity), float64(s.cfg.RateRefill), float64(s.cfg.RateSeconds)
	if authWrite {
		capacity, refill, seconds = 25, 25, 60
	}
	if capacity <= 0 || refill <= 0 || seconds <= 0 {
		return true
	}
	key := client
	if authWrite {
		key = "auth:" + client
	}
	now := time.Now()
	s.limitMu.Lock()
	defer s.limitMu.Unlock()
	bucket, ok := s.limits[key]
	if !ok {
		bucket = rateBucket{tokens: capacity, updated: now}
	}
	bucket.tokens = math.Min(capacity, bucket.tokens+now.Sub(bucket.updated).Seconds()*refill/seconds)
	bucket.updated = now
	if bucket.tokens < 1 {
		s.limits[key] = bucket
		return false
	}
	bucket.tokens--
	s.limits[key] = bucket
	if len(s.limits) > 10000 {
		for k, v := range s.limits {
			if now.Sub(v.updated) > 10*time.Minute {
				delete(s.limits, k)
			}
		}
	}
	return true
}

func requiresAdmin(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/admin/whatsapp/") ||
		(r.URL.Path == "/alertas" || strings.HasPrefix(r.URL.Path, "/alertas/")) && r.Method == http.MethodPost
}

func requiresAuth(r *http.Request) bool {
	path := r.URL.Path
	if path == "/" || strings.HasPrefix(path, "/health") || path == "/openapi.yaml" || path == "/v3/api-docs" ||
		strings.HasPrefix(path, "/swagger-ui") || strings.HasPrefix(path, "/auth/") ||
		strings.HasPrefix(path, "/telemetria/") || strings.HasPrefix(path, "/risco/") ||
		strings.HasPrefix(path, "/uploads/") {
		if strings.HasPrefix(path, "/auth/") {
			return path == "/auth/me"
		}
		return false
	}
	if path == "/alertas" || strings.HasPrefix(path, "/alertas/") {
		return r.Method != http.MethodGet
	}
	return true
}

func allowedOrigin(origin string, cfg config.Config) bool {
	configured := strings.Split(cfg.CORSOrigins, ",")
	for _, candidate := range configured {
		if strings.TrimSpace(candidate) == origin {
			return true
		}
	}
	return false
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return false
	}
	return decoder.Decode(new(any)) == io.EOF
}

func writeError(w http.ResponseWriter, r *http.Request, status int, message string) {
	text := http.StatusText(status)
	writeJSON(w, status, map[string]any{
		"timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		"status":    status, "error": text, "message": message, "path": r.URL.Path,
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
