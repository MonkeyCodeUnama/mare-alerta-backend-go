package httpserver

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/MonkeyCodeUnama/mare-alerta-backend-go/internal/auth"
)

type criticalItem struct {
	ID                int64   `json:"id"`
	Nome              string  `json:"nome"`
	Descricao         *string `json:"descricao"`
	EstabelecimentoID int64   `json:"estabelecimentoId"`
	Name              string  `json:"name"`
	Description       *string `json:"description"`
	EstablishmentID   int64   `json:"establishmentId"`
}

type criticalItemRequest struct {
	Nome              string  `json:"nome"`
	Name              string  `json:"name"`
	ItemNome          string  `json:"itemNome"`
	Descricao         *string `json:"descricao"`
	Description       *string `json:"description"`
	EstabelecimentoID *int64  `json:"estabelecimentoId"`
	EstabelcimentoID  *int64  `json:"estabelcimentoId"`
	EstablishmentID   *int64  `json:"establishmentId"`
}

func (req criticalItemRequest) values(user auth.User) (string, *string, int64) {
	name := req.Nome
	if name == "" {
		name = req.Name
	}
	if name == "" {
		name = req.ItemNome
	}
	description := req.Descricao
	if description == nil {
		description = req.Description
	}
	id := user.EstabelecimentoID
	if req.EstabelecimentoID != nil {
		id = *req.EstabelecimentoID
	}
	if req.EstabelcimentoID != nil {
		id = *req.EstabelcimentoID
	}
	if req.EstablishmentID != nil {
		id = *req.EstablishmentID
	}
	return strings.TrimSpace(name), description, id
}

func (s *Server) createCriticalItem(w http.ResponseWriter, r *http.Request) {
	var req criticalItemRequest
	if !decodeJSON(w, r, &req) {
		writeError(w, r, http.StatusBadRequest, "Verifique os campos preenchidos e tente novamente.")
		return
	}
	user, _ := r.Context().Value(userContextKey{}).(auth.User)
	name, description, estID := req.values(user)
	if name == "" {
		writeError(w, r, http.StatusBadRequest, "O nome do item é obrigatório")
		return
	}
	item, err := s.insertCriticalItem(r, estID, name, description)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "Não foi possível criar o item crítico.")
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) insertCriticalItem(r *http.Request, estID int64, name string, description *string) (criticalItem, error) {
	var item criticalItem
	err := s.db.QueryRow(r.Context(), `
		INSERT INTO itens_criticos(nome,descricao,estabelecimento_id) VALUES($1,$2,$3)
		RETURNING id,nome,descricao,estabelecimento_id
	`, name, description, estID).Scan(&item.ID, &item.Nome, &item.Descricao, &item.EstabelecimentoID)
	item.Name, item.Description, item.EstablishmentID = item.Nome, item.Descricao, item.EstabelecimentoID
	return item, err
}

func (s *Server) listCriticalItems(w http.ResponseWriter, r *http.Request) {
	user, _ := r.Context().Value(userContextKey{}).(auth.User)
	id := queryInt64(r, "estabelecimentoId", user.EstabelecimentoID)
	if id == user.EstabelecimentoID {
		id = queryInt64(r, "estabelcimentoId", user.EstabelecimentoID)
	}
	rows, err := s.db.Query(r.Context(), `SELECT id,nome,descricao,estabelecimento_id FROM itens_criticos WHERE estabelecimento_id=$1 ORDER BY id`, id)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível listar os itens críticos.")
		return
	}
	defer rows.Close()
	items := make([]criticalItem, 0)
	for rows.Next() {
		var item criticalItem
		if err := rows.Scan(&item.ID, &item.Nome, &item.Descricao, &item.EstabelecimentoID); err != nil {
			writeError(w, r, http.StatusInternalServerError, "Não foi possível listar os itens críticos.")
			return
		}
		item.Name, item.Description, item.EstablishmentID = item.Nome, item.Descricao, item.EstabelecimentoID
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) getCriticalItem(w http.ResponseWriter, r *http.Request) {
	item, ok := s.loadCriticalItem(w, r, r.PathValue("id"))
	if ok {
		writeJSON(w, http.StatusOK, item)
	}
}

func (s *Server) loadCriticalItem(w http.ResponseWriter, r *http.Request, raw string) (criticalItem, bool) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "ID inválido")
		return criticalItem{}, false
	}
	var item criticalItem
	err = s.db.QueryRow(r.Context(), `SELECT id,nome,descricao,estabelecimento_id FROM itens_criticos WHERE id=$1`, id).Scan(&item.ID, &item.Nome, &item.Descricao, &item.EstabelecimentoID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "Item crítico não encontrado")
		return criticalItem{}, false
	}
	item.Name, item.Description, item.EstablishmentID = item.Nome, item.Descricao, item.EstabelecimentoID
	return item, true
}

func (s *Server) updateCriticalItem(w http.ResponseWriter, r *http.Request) {
	old, ok := s.loadCriticalItem(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var req criticalItemRequest
	if !decodeJSON(w, r, &req) {
		writeError(w, r, http.StatusBadRequest, "Verifique os campos preenchidos e tente novamente.")
		return
	}
	user, _ := r.Context().Value(userContextKey{}).(auth.User)
	name, description, estID := req.values(user)
	if name == "" {
		name = old.Nome
	}
	if description == nil {
		description = old.Descricao
	}
	if estID == user.EstabelecimentoID {
		estID = old.EstabelecimentoID
	}
	var item criticalItem
	err := s.db.QueryRow(r.Context(), `UPDATE itens_criticos SET nome=$2,descricao=$3,estabelecimento_id=$4 WHERE id=$1 RETURNING id,nome,descricao,estabelecimento_id`, old.ID, name, description, estID).Scan(&item.ID, &item.Nome, &item.Descricao, &item.EstabelecimentoID)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "Não foi possível atualizar o item crítico.")
		return
	}
	item.Name, item.Description, item.EstablishmentID = item.Nome, item.Descricao, item.EstabelecimentoID
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) deleteCriticalItem(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "ID inválido")
		return
	}
	tag, err := s.db.Exec(r.Context(), `DELETE FROM itens_criticos WHERE id=$1`, id)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível excluir o item crítico.")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, r, http.StatusNotFound, "Item crítico não encontrado")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
