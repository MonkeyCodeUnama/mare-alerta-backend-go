package httpserver

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/MonkeyCodeUnama/mare-alerta-backend-go/internal/auth"
)

type checklistItem struct {
	ID                int64      `json:"id"`
	EstabelecimentoID int64      `json:"estabelecimentoId"`
	Titulo            string     `json:"titulo"`
	Descricao         *string    `json:"descricao"`
	Categoria         *string    `json:"categoria"`
	Status            string     `json:"status"`
	Prioridade        string     `json:"prioridade"`
	Ordem             int        `json:"ordem"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         *time.Time `json:"updatedAt"`
}

type checklistRequest struct {
	EstabelecimentoID *int64  `json:"estabelecimentoId"`
	Titulo            string  `json:"titulo"`
	Descricao         *string `json:"descricao"`
	Categoria         *string `json:"categoria"`
	Status            string  `json:"status"`
	Prioridade        string  `json:"prioridade"`
	Ordem             *int    `json:"ordem"`
}

func (s *Server) createChecklist(w http.ResponseWriter, r *http.Request) {
	var req checklistRequest
	if !decodeJSON(w, r, &req) || strings.TrimSpace(req.Titulo) == "" {
		writeError(w, r, http.StatusBadRequest, "O título é obrigatório")
		return
	}
	user, _ := r.Context().Value(userContextKey{}).(auth.User)
	establishmentID := user.EstabelecimentoID
	if req.EstabelecimentoID != nil {
		establishmentID = *req.EstabelecimentoID
	}
	status := checklistDefault(req.Status, "PENDENTE")
	priority := checklistDefault(req.Prioridade, "MEDIA")
	order := 0
	if req.Ordem != nil {
		order = *req.Ordem
	}
	item, err := s.insertChecklist(r, establishmentID, req.Titulo, req.Descricao, req.Categoria, status, priority, order)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "Não foi possível criar o item de checklist.")
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) insertChecklist(r *http.Request, establishmentID int64, title string, description, category *string, status, priority string, order int) (checklistItem, error) {
	var item checklistItem
	err := s.db.QueryRow(r.Context(), `
		INSERT INTO itens_checklist(estabelecimento_id,titulo,descricao,categoria,status,prioridade,ordem)
		VALUES($1,$2,$3,$4,$5,$6,$7)
		RETURNING id,estabelecimento_id,titulo,descricao,categoria,status,prioridade,ordem,created_at,updated_at
	`, establishmentID, strings.TrimSpace(title), description, category, status, priority, order).Scan(
		&item.ID, &item.EstabelecimentoID, &item.Titulo, &item.Descricao, &item.Categoria,
		&item.Status, &item.Prioridade, &item.Ordem, &item.CreatedAt, &item.UpdatedAt,
	)
	return item, err
}

func (s *Server) listChecklist(w http.ResponseWriter, r *http.Request) {
	user, _ := r.Context().Value(userContextKey{}).(auth.User)
	id := queryInt64(r, "estabelecimentoId", user.EstabelecimentoID)
	if id == 0 {
		id = queryInt64(r, "estabelcimentoId", user.EstabelecimentoID)
	}
	status := r.URL.Query().Get("statusChecklist")
	rows, err := s.db.Query(r.Context(), `
		SELECT id,estabelecimento_id,titulo,descricao,categoria,status,prioridade,ordem,created_at,updated_at
		FROM itens_checklist WHERE estabelecimento_id=$1 AND ($2='' OR status=$2) ORDER BY ordem,id
	`, id, status)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível listar o checklist.")
		return
	}
	defer rows.Close()
	items := make([]checklistItem, 0)
	for rows.Next() {
		var item checklistItem
		if err := rows.Scan(&item.ID, &item.EstabelecimentoID, &item.Titulo, &item.Descricao, &item.Categoria, &item.Status, &item.Prioridade, &item.Ordem, &item.CreatedAt, &item.UpdatedAt); err != nil {
			writeError(w, r, http.StatusInternalServerError, "Não foi possível listar o checklist.")
			return
		}
		items = append(items, item)
	}
	if rows.Err() != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível listar o checklist.")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) checklistSummary(w http.ResponseWriter, r *http.Request) {
	user, _ := r.Context().Value(userContextKey{}).(auth.User)
	id := queryInt64(r, "estabelecimentoId", user.EstabelecimentoID)
	var total, completed int64
	err := s.db.QueryRow(r.Context(), `SELECT count(*),count(*) FILTER (WHERE status='CONCLUIDO') FROM itens_checklist WHERE estabelecimento_id=$1`, id).Scan(&total, &completed)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível obter o resumo.")
		return
	}
	pct := 0
	if total > 0 {
		pct = int(float64(completed)/float64(total)*100 + 0.5)
	}
	writeJSON(w, http.StatusOK, map[string]any{"totalItens": total, "concluidos": completed, "pendentes": total - completed, "percentualConcluido": pct, "progressoFormatado": strconv.Itoa(pct) + "%", "prontoParaInundacao": total > 0 && total == completed})
}

func (s *Server) getChecklist(w http.ResponseWriter, r *http.Request) {
	s.getChecklistByID(w, r, r.PathValue("id"))
}

func (s *Server) getChecklistByID(w http.ResponseWriter, r *http.Request, rawID string) (checklistItem, bool) {
	id, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "ID inválido")
		return checklistItem{}, false
	}
	var item checklistItem
	err = s.db.QueryRow(r.Context(), `SELECT id,estabelecimento_id,titulo,descricao,categoria,status,prioridade,ordem,created_at,updated_at FROM itens_checklist WHERE id=$1`, id).Scan(
		&item.ID, &item.EstabelecimentoID, &item.Titulo, &item.Descricao, &item.Categoria, &item.Status, &item.Prioridade, &item.Ordem, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "Item de checklist não encontrado")
		return checklistItem{}, false
	}
	return item, true
}

func (s *Server) updateChecklist(w http.ResponseWriter, r *http.Request) {
	old, ok := s.getChecklistByID(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var req checklistRequest
	if !decodeJSON(w, r, &req) {
		writeError(w, r, http.StatusBadRequest, "Verifique os campos preenchidos e tente novamente.")
		return
	}
	title := old.Titulo
	if strings.TrimSpace(req.Titulo) != "" {
		title = req.Titulo
	}
	description, category := old.Descricao, old.Categoria
	if req.Descricao != nil {
		description = req.Descricao
	}
	if req.Categoria != nil {
		category = req.Categoria
	}
	status, priority, order := old.Status, old.Prioridade, old.Ordem
	if req.Status != "" {
		status = req.Status
	}
	if req.Prioridade != "" {
		priority = req.Prioridade
	}
	if req.Ordem != nil {
		order = *req.Ordem
	}
	var item checklistItem
	err := s.db.QueryRow(r.Context(), `
		UPDATE itens_checklist SET titulo=$2,descricao=$3,categoria=$4,status=$5,prioridade=$6,ordem=$7,updated_at=CURRENT_TIMESTAMP
		WHERE id=$1 RETURNING id,estabelecimento_id,titulo,descricao,categoria,status,prioridade,ordem,created_at,updated_at
	`, old.ID, title, description, category, status, priority, order).Scan(&item.ID, &item.EstabelecimentoID, &item.Titulo, &item.Descricao, &item.Categoria, &item.Status, &item.Prioridade, &item.Ordem, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "Não foi possível atualizar o item.")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) toggleChecklist(w http.ResponseWriter, r *http.Request) {
	s.setChecklistStatus(w, r, false)
}

func (s *Server) completeChecklist(w http.ResponseWriter, r *http.Request) {
	s.setChecklistStatus(w, r, true)
}

func (s *Server) setChecklistStatus(w http.ResponseWriter, r *http.Request, complete bool) {
	old, ok := s.getChecklistByID(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	status := "CONCLUIDO"
	if !complete && old.Status == "CONCLUIDO" {
		status = "PENDENTE"
	}
	var item checklistItem
	err := s.db.QueryRow(r.Context(), `UPDATE itens_checklist SET status=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$1 RETURNING id,estabelecimento_id,titulo,descricao,categoria,status,prioridade,ordem,created_at,updated_at`, old.ID, status).Scan(
		&item.ID, &item.EstabelecimentoID, &item.Titulo, &item.Descricao, &item.Categoria, &item.Status, &item.Prioridade, &item.Ordem, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível atualizar o item.")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) deleteChecklist(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "ID inválido")
		return
	}
	tag, err := s.db.Exec(r.Context(), `DELETE FROM itens_checklist WHERE id=$1`, id)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível excluir o item.")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, r, http.StatusNotFound, "Item de checklist não encontrado")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) generateChecklist(w http.ResponseWriter, r *http.Request) {
	user, _ := r.Context().Value(userContextKey{}).(auth.User)
	id := queryInt64(r, "estabelecimentoId", user.EstabelecimentoID)
	_, err := s.db.Exec(r.Context(), `
		INSERT INTO itens_checklist(estabelecimento_id,titulo,descricao,categoria,status,prioridade,ordem)
		SELECT $1, v.titulo, v.descricao, v.categoria, 'PENDENTE', v.prioridade, v.ordem
		FROM (VALUES
			('Instalar barreiras de contenção nas entradas','Posicionar comportas ou sacos de contenção para retardar invasão da maré.','INFRAESTRUTURA','ALTA',1),
			('Elevar equipamentos eletrônicos e computadores','Retirar nobreaks, cabos e fiações de áreas suscetíveis ao alagamento.','TI','ALTA',2),
			('Desligar disjuntor de energia geral','Cortar fornecimento elétrico de pavimentos inundáveis antes do horário de pico da maré.','SEGURANCA','ALTA',3),
			('Acondicionar documentos e valores em local estanque','Guardar contratos, notas fiscais e valores em recipientes impermeáveis em nível elevado.','ADMINISTRATIVO','MEDIA',4)
		) AS v(titulo,descricao,categoria,prioridade,ordem)
		WHERE NOT EXISTS (SELECT 1 FROM itens_checklist c WHERE c.estabelecimento_id=$1 AND c.titulo=v.titulo)
	`, id)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível gerar o checklist.")
		return
	}
	r.URL.RawQuery = "estabelecimentoId=" + strconv.FormatInt(id, 10)
	s.listChecklistCreated(w, r)
}

func (s *Server) listChecklistCreated(w http.ResponseWriter, r *http.Request) {
	// Generate endpoint is a create operation; return the created/current items as Java does.
	user, _ := r.Context().Value(userContextKey{}).(auth.User)
	id := queryInt64(r, "estabelecimentoId", user.EstabelecimentoID)
	rows, err := s.db.Query(r.Context(), `SELECT id,estabelecimento_id,titulo,descricao,categoria,status,prioridade,ordem,created_at,updated_at FROM itens_checklist WHERE estabelecimento_id=$1 ORDER BY ordem,id`, id)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível listar o checklist.")
		return
	}
	defer rows.Close()
	items := make([]checklistItem, 0)
	for rows.Next() {
		var item checklistItem
		if rows.Scan(&item.ID, &item.EstabelecimentoID, &item.Titulo, &item.Descricao, &item.Categoria, &item.Status, &item.Prioridade, &item.Ordem, &item.CreatedAt, &item.UpdatedAt) == nil {
			items = append(items, item)
		}
	}
	writeJSON(w, http.StatusCreated, items)
}

func queryInt64(r *http.Request, key string, fallback int64) int64 {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return fallback
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return fallback
	}
	return id
}

func checklistDefault(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
