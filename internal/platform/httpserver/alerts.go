package httpserver

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/MonkeyCodeUnama/mare-alerta-backend-go/internal/auth"
)

type alertRequest struct {
	EstabelecimentoID *int64 `json:"estabelecimentoId"`
	Bairro            string `json:"bairro"`
	NivelRisco        string `json:"nivelRisco"`
	Mensagem          string `json:"mensagem"`
	TipoAlerta        string `json:"tipoAlerta"`
	OrigemAlerta      string `json:"origemAlerta"`
}

type alertResponse struct {
	ID                  int64     `json:"id"`
	EstabelecimentoID   int64     `json:"estabelecimentoId"`
	EstabelecimentoNome string    `json:"estabelecimentoNome"`
	NivelRisco          string    `json:"nivelRisco"`
	Mensagem            string    `json:"mensagem"`
	TipoAlerta          string    `json:"tipoAlerta"`
	OrigemAlerta        string    `json:"origemAlerta"`
	DataEnvio           time.Time `json:"dataEnvio"`
}

func (s *Server) listAlerts(w http.ResponseWriter, r *http.Request) {
	user, authenticated := r.Context().Value(userContextKey{}).(auth.User)
	var rowsErr error
	var items []alertResponse
	if authenticated && user.Role != "ADMIN" {
		items, rowsErr = s.queryAlerts(r, user.EstabelecimentoID)
	} else if raw := r.URL.Query().Get("estabelecimentoId"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "estabelecimentoId inválido")
			return
		}
		items, rowsErr = s.queryAlerts(r, id)
	} else {
		items, rowsErr = s.queryAlerts(r, 0)
	}
	if rowsErr != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível listar os alertas.")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) queryAlerts(r *http.Request, establishmentID int64) ([]alertResponse, error) {
	rows, err := s.db.Query(r.Context(), `
		SELECT a.id,a.estabelecimento_id,e.nome,a.nivel_risco,a.mensagem,a.tipo_alerta,a.origem_alerta,a.data_envio
		FROM alerta a JOIN estabelecimento e ON e.id=a.estabelecimento_id
		WHERE ($1=0 OR a.estabelecimento_id=$1) ORDER BY a.data_envio DESC
	`, establishmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]alertResponse, 0)
	for rows.Next() {
		var a alertResponse
		if err := rows.Scan(&a.ID, &a.EstabelecimentoID, &a.EstabelecimentoNome, &a.NivelRisco, &a.Mensagem, &a.TipoAlerta, &a.OrigemAlerta, &a.DataEnvio); err != nil {
			return nil, err
		}
		items = append(items, a)
	}
	return items, rows.Err()
}

func (s *Server) createAlert(w http.ResponseWriter, r *http.Request) {
	var req alertRequest
	if !decodeJSON(w, r, &req) || !validAlert(req) {
		writeError(w, r, http.StatusBadRequest, "Verifique os campos preenchidos e tente novamente.")
		return
	}
	user, _ := r.Context().Value(userContextKey{}).(auth.User)
	id := user.EstabelecimentoID
	if id == 0 && req.EstabelecimentoID != nil {
		id = *req.EstabelecimentoID
	}
	if id == 0 {
		writeError(w, r, http.StatusUnauthorized, "usuário não autenticado")
		return
	}
	alert, err := s.createOneAlert(r, req, id)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "Não foi possível criar o alerta.")
		return
	}
	writeJSON(w, http.StatusCreated, alert)
}

func (s *Server) createNeighborhoodAlerts(w http.ResponseWriter, r *http.Request) {
	var req alertRequest
	if !decodeJSON(w, r, &req) || req.Bairro == "" || !validAlert(req) {
		writeError(w, r, http.StatusBadRequest, "Verifique os campos preenchidos e tente novamente.")
		return
	}
	rows, err := s.db.Query(r.Context(), `SELECT id FROM estabelecimento WHERE bairro=$1 AND ativo=TRUE AND deleted_at IS NULL ORDER BY id`, strings.ToUpper(req.Bairro))
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível consultar estabelecimentos.")
		return
	}
	defer rows.Close()
	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	items := make([]alertResponse, 0, len(ids))
	for _, id := range ids {
		item, e := s.createOneAlert(r, req, id)
		if e != nil {
			writeError(w, r, http.StatusInternalServerError, "Não foi possível registrar todos os alertas.")
			return
		}
		items = append(items, item)
	}
	writeJSON(w, http.StatusCreated, items)
}

func validAlert(req alertRequest) bool {
	return req.NivelRisco != "" && req.Mensagem != "" && req.TipoAlerta != ""
}

func (s *Server) createOneAlert(r *http.Request, req alertRequest, estID int64) (alertResponse, error) {
	if req.OrigemAlerta == "" {
		req.OrigemAlerta = "AUTOMATICO"
	}
	var a alertResponse
	err := s.db.QueryRow(r.Context(), `
		INSERT INTO alerta(estabelecimento_id,nivel_risco,mensagem,tipo_alerta,origem_alerta)
		VALUES($1,$2,$3,$4,$5)
		RETURNING id,estabelecimento_id,(SELECT nome FROM estabelecimento WHERE id=$1),nivel_risco,mensagem,tipo_alerta,origem_alerta,data_envio
	`, estID, req.NivelRisco, req.Mensagem, req.TipoAlerta, req.OrigemAlerta).Scan(&a.ID, &a.EstabelecimentoID, &a.EstabelecimentoNome, &a.NivelRisco, &a.Mensagem, &a.TipoAlerta, &a.OrigemAlerta, &a.DataEnvio)
	if err != nil {
		return a, err
	}
	s.dispatchAlert(r, a)
	return a, nil
}

func (s *Server) dispatchAlert(r *http.Request, a alertResponse) {
	var phone, bairro *string
	_ = s.db.QueryRow(r.Context(), `SELECT telefone,bairro FROM estabelecimento WHERE id=$1`, a.EstabelecimentoID).Scan(&phone, &bairro)
	if phone == nil || strings.TrimSpace(*phone) == "" {
		return
	}
	formatted := formatPhone(*phone)
	now := time.Now().UTC()
	var sendID int64
	err := s.db.QueryRow(r.Context(), `INSERT INTO envios_alerta_whatsapp(alerta_id,estabelecimento_id,telefone_destinatario,status_envio,tentativas,criado_em) VALUES($1,$2,$3,'PENDENTE',0,$4) RETURNING id`, a.ID, a.EstabelecimentoID, formatted, now).Scan(&sendID)
	if err != nil {
		return
	}
	message := fmt.Sprintf("🚨 *MARÉ ALERTA — DEFESA CIVIL*\n\n⚠️ *Risco:* %s\n📍 *Bairro:* %s\n🏪 *Estabelecimento:* %s\n\n📢 *Comunicado:* %s", a.NivelRisco, displayBairro(bairro), a.EstabelecimentoNome, a.Mensagem)
	var msgID *string
	var sendErr string
	if s.whatsApp == nil {
		sendErr = "WhatsApp não inicializado"
	} else {
		id, err := s.whatsApp.SendText(r.Context(), formatted, message)
		if err != nil {
			sendErr = err.Error()
		} else if id != "" {
			msgID = &id
		}
	}
	status := "ENVIADO"
	sent := any(time.Now().UTC())
	if sendErr != "" {
		status = "FALHA"
		sent = nil
	}
	_, _ = s.db.Exec(r.Context(), `UPDATE envios_alerta_whatsapp SET status_envio=$2,whatsapp_message_id=$3,tentativas=1,erro_mensagem=$4,enviado_em=$5 WHERE id=$1`, sendID, status, msgID, nullableText(sendErr), sent)
}

func formatPhone(raw string) string {
	var digits strings.Builder
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	value := digits.String()
	if len(value) == 8 || len(value) == 9 {
		return "5591" + value
	}
	if len(value) == 10 || len(value) == 11 {
		return "55" + value
	}
	return value
}
func displayBairro(value *string) string {
	if value == nil {
		return "Belém"
	}
	return strings.ReplaceAll(strings.ToLower(*value), "_", " ")
}
func nullableText(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func (s *Server) getAlert(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "ID inválido")
		return
	}
	var a alertResponse
	err = s.db.QueryRow(r.Context(), `SELECT a.id,a.estabelecimento_id,e.nome,a.nivel_risco,a.mensagem,a.tipo_alerta,a.origem_alerta,a.data_envio FROM alerta a JOIN estabelecimento e ON e.id=a.estabelecimento_id WHERE a.id=$1`, id).Scan(&a.ID, &a.EstabelecimentoID, &a.EstabelecimentoNome, &a.NivelRisco, &a.Mensagem, &a.TipoAlerta, &a.OrigemAlerta, &a.DataEnvio)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "Alerta não encontrado")
		return
	}
	if user, ok := r.Context().Value(userContextKey{}).(auth.User); ok && user.Role != "ADMIN" && user.EstabelecimentoID != a.EstabelecimentoID {
		writeError(w, r, http.StatusForbidden, "sem permissão para acessar este alerta")
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) alertWhatsAppSends(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "ID inválido")
		return
	}
	if user, ok := r.Context().Value(userContextKey{}).(auth.User); ok && user.Role != "ADMIN" {
		var establishmentID int64
		if s.db.QueryRow(r.Context(), `SELECT estabelecimento_id FROM alerta WHERE id=$1`, id).Scan(&establishmentID) != nil {
			writeError(w, r, http.StatusNotFound, "Alerta não encontrado")
			return
		}
		if establishmentID != user.EstabelecimentoID {
			writeError(w, r, http.StatusForbidden, "sem permissão para acessar este alerta")
			return
		}
	}
	rows, err := s.db.Query(r.Context(), `SELECT id,telefone_destinatario,status_envio,whatsapp_message_id,tentativas,erro_mensagem,criado_em,enviado_em FROM envios_alerta_whatsapp WHERE alerta_id=$1 ORDER BY criado_em`, id)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível consultar os envios.")
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var sendID int64
		var phone, status string
		var messageID, sendError *string
		var attempts int
		var created time.Time
		var sent *time.Time
		if rows.Scan(&sendID, &phone, &status, &messageID, &attempts, &sendError, &created, &sent) != nil {
			continue
		}
		items = append(items, map[string]any{"id": sendID, "telefoneDestinatario": phone, "statusEnvio": status, "whatsappMessageId": messageID, "tentativas": attempts, "erroMensagem": sendError, "criadoEm": created, "enviadoEm": sent})
	}
	writeJSON(w, http.StatusOK, items)
}
