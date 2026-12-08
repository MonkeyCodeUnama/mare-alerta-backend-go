package httpserver

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type whatsappConfig struct {
	Instance  string  `json:"instancia"`
	Phone     *string `json:"telefoneRemetente"`
	Active    bool    `json:"ativo"`
	Automatic bool    `json:"enviarAlertasAutomaticos"`
}

func (s *Server) loadWhatsAppConfig(ctx context.Context) (whatsappConfig, error) {
	var c whatsappConfig
	_, err := s.db.Exec(ctx, `
		INSERT INTO configuracao_whatsapp(instancia) VALUES($1)
		ON CONFLICT(instancia) DO NOTHING
	`, s.cfg.EvolutionInstance)
	if err != nil {
		return c, err
	}
	err = s.db.QueryRow(ctx, `SELECT instancia,telefone_remetente,ativo,enviar_alertas_automaticos FROM configuracao_whatsapp WHERE instancia=$1`, s.cfg.EvolutionInstance).Scan(&c.Instance, &c.Phone, &c.Active, &c.Automatic)
	return c, err
}

func (s *Server) whatsappStatus(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.loadWhatsAppConfig(r.Context())
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível carregar a configuração do WhatsApp.")
		return
	}
	status := map[string]any{"estado": "OFFLINE", "telefone": nil, "nome": nil, "foto": nil}
	if s.whatsApp != nil {
		status = s.whatsApp.Status()
	}
	if cfg.Phone != nil && status["estado"] == "open" {
		status["telefone"] = cfg.Phone
	}
	writeJSON(w, http.StatusOK, map[string]any{"instancia": cfg.Instance, "estado": status["estado"], "telefone": status["telefone"], "nome": status["nome"], "foto": status["foto"], "ativo": cfg.Active, "enviarAlertasAutomaticos": cfg.Automatic})
}

func (s *Server) whatsappQR(w http.ResponseWriter, r *http.Request) {
	if s.whatsApp == nil {
		writeError(w, r, http.StatusServiceUnavailable, "WhatsApp não inicializado.")
		return
	}
	result, err := s.whatsApp.QR(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "Não foi possível gerar o QR Code.")
		return
	}
	writeJSON(w, http.StatusOK, result)
}
func (s *Server) whatsappConnect(w http.ResponseWriter, r *http.Request) {
	s.whatsappAction(w, r, s.whatsApp.Connect)
}
func (s *Server) whatsappReconnect(w http.ResponseWriter, r *http.Request) {
	s.whatsappAction(w, r, s.whatsApp.Reconnect)
}
func (s *Server) whatsappDisconnect(w http.ResponseWriter, r *http.Request) {
	if s.whatsApp == nil {
		writeError(w, r, http.StatusServiceUnavailable, "WhatsApp não inicializado.")
		return
	}
	data, err := s.whatsApp.Disconnect(r.Context())
	if err != nil {
		writeError(w, r, http.StatusBadGateway, "Não foi possível desconectar o WhatsApp.")
		return
	}
	_, _ = s.db.Exec(r.Context(), `UPDATE configuracao_whatsapp SET telefone_remetente=NULL,atualizado_em=CURRENT_TIMESTAMP WHERE instancia=$1`, s.cfg.EvolutionInstance)
	writeJSON(w, http.StatusOK, data)
}

func (s *Server) whatsappAction(w http.ResponseWriter, r *http.Request, action func(context.Context) (map[string]any, error)) {
	if s.whatsApp == nil {
		writeError(w, r, http.StatusServiceUnavailable, "WhatsApp não inicializado.")
		return
	}
	result, err := action(r.Context())
	if err != nil {
		writeError(w, r, http.StatusConflict, "Não foi possível iniciar a conexão do WhatsApp: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) whatsappTest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Phone   string `json:"telefone"`
		Message string `json:"mensagem"`
	}
	if !decodeJSON(w, r, &req) || strings.TrimSpace(req.Phone) == "" || strings.TrimSpace(req.Message) == "" {
		writeError(w, r, http.StatusBadRequest, "Telefone e mensagem são obrigatórios.")
		return
	}
	if s.whatsApp == nil || s.whatsApp.Status()["estado"] != "open" {
		writeError(w, r, http.StatusConflict, "O WhatsApp ainda não está conectado. Gere e leia o QR Code primeiro.")
		return
	}
	phone := formatPhone(req.Phone)
	_, err := s.whatsApp.SendText(r.Context(), phone, req.Message)
	if err != nil {
		writeError(w, r, http.StatusBadGateway, "Não foi possível enviar a mensagem pela Evolution API. Verifique se o número possui WhatsApp e se a sessão está ativa.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) whatsappSettings(w http.ResponseWriter, r *http.Request) {
	active, err1 := strconv.ParseBool(r.URL.Query().Get("ativo"))
	automatic, err2 := strconv.ParseBool(r.URL.Query().Get("enviarAlertasAutomaticos"))
	if err1 != nil || err2 != nil {
		writeError(w, r, http.StatusBadRequest, "Parâmetros de configuração inválidos.")
		return
	}
	_, err := s.db.Exec(r.Context(), `INSERT INTO configuracao_whatsapp(instancia,ativo,enviar_alertas_automaticos) VALUES($1,$2,$3) ON CONFLICT(instancia) DO UPDATE SET ativo=EXCLUDED.ativo,enviar_alertas_automaticos=EXCLUDED.enviar_alertas_automaticos,atualizado_em=CURRENT_TIMESTAMP`, s.cfg.EvolutionInstance, active, automatic)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível atualizar a configuração.")
		return
	}
	s.whatsappStatus(w, r)
}

func (s *Server) whatsappHistory(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, e := strconv.Atoi(raw); e == nil {
			limit = n
		}
	}
	if limit < 1 {
		limit = 1
	}
	if limit > 100 {
		limit = 100
	}
	rows, err := s.db.Query(r.Context(), `
		SELECT e.id,e.telefone_destinatario,e.status_envio,e.erro_mensagem,e.criado_em,e.enviado_em,s.nome,s.responsavel
		FROM envios_alerta_whatsapp e LEFT JOIN estabelecimento s ON s.id=e.estabelecimento_id
		ORDER BY e.criado_em DESC LIMIT $1
	`, limit)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível consultar o histórico.")
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id int64
		var phone, status string
		var sendError, name, owner *string
		var created time.Time
		var sent *time.Time
		if rows.Scan(&id, &phone, &status, &sendError, &created, &sent, &name, &owner) != nil {
			continue
		}
		masked := "***"
		if len(phone) >= 4 {
			masked = "***" + phone[len(phone)-4:]
		}
		items = append(items, map[string]any{"id": id, "telefoneDestinatario": masked, "statusEnvio": status, "erroMensagem": sendError, "criadoEm": created, "enviadoEm": sent, "estabelecimentoNome": name, "responsavel": owner})
	}
	writeJSON(w, http.StatusOK, items)
}
