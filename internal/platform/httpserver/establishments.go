package httpserver

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/MonkeyCodeUnama/mare-alerta-backend-go/internal/auth"
)

type establishmentUpdate struct {
	Nome              *string   `json:"nome"`
	Name              *string   `json:"name"`
	Documento         *string   `json:"documento"`
	CNPJ              *string   `json:"cnpj"`
	Responsavel       *string   `json:"responsavel"`
	Owner             *string   `json:"owner"`
	Bairro            *string   `json:"bairro"`
	Neighborhood      *string   `json:"neighborhood"`
	Logradouro        *string   `json:"logradouro"`
	Street            *string   `json:"street"`
	Numero            *string   `json:"numero"`
	Number            *string   `json:"number"`
	Complemento       *string   `json:"complemento"`
	CEP               *string   `json:"cep"`
	Municipio         *string   `json:"municipio"`
	UF                *string   `json:"uf"`
	Telefone          *string   `json:"telefone"`
	TipoNegocio       *string   `json:"tipoNegocio"`
	Type              *string   `json:"type"`
	Dias              *[]string `json:"dias"`
	Days              *[]string `json:"days"`
	HorarioAbertura   *string   `json:"horarioAbertura"`
	Opening           *string   `json:"opening"`
	HorarioFechamento *string   `json:"horarioFechamento"`
	Closing           *string   `json:"closing"`
	ItensCriticos     *[]string `json:"itensCriticos"`
	CriticalItems     *[]string `json:"criticalItems"`
}

func (s *Server) myEstablishment(w http.ResponseWriter, r *http.Request) {
	user, _ := r.Context().Value(userContextKey{}).(auth.User)
	s.writeEstablishment(w, r, user.EstabelecimentoID, http.StatusOK)
}

func (s *Server) getEstablishment(w http.ResponseWriter, r *http.Request) {
	user, _ := r.Context().Value(userContextKey{}).(auth.User)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "ID inválido")
		return
	}
	if user.EstabelecimentoID != id {
		writeError(w, r, http.StatusForbidden, "sem permissão para acessar este estabelecimento")
		return
	}
	s.writeEstablishment(w, r, id, http.StatusOK)
}

func (s *Server) listEstablishments(w http.ResponseWriter, r *http.Request) {
	user, _ := r.Context().Value(userContextKey{}).(auth.User)
	s.writeEstablishment(w, r, user.EstabelecimentoID, http.StatusOK)
}

func (s *Server) writeEstablishment(w http.ResponseWriter, r *http.Request, id int64, status int) {
	var result map[string]any
	var name, kind, owner, neighborhood, street, number, municipality, state string
	var document, complement, postalCode, phone *string
	var active bool
	err := s.db.QueryRow(r.Context(), `
		SELECT nome,documento,tipo_negocio,responsavel,bairro,logradouro,numero,complemento,cep,municipio,uf,telefone,ativo
		FROM estabelecimento WHERE id=$1 AND deleted_at IS NULL
	`, id).Scan(&name, &document, &kind, &owner, &neighborhood, &street, &number, &complement, &postalCode, &municipality, &state, &phone, &active)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "Estabelecimento não encontrado")
		return
	}
	days := make([]string, 0)
	var opening, closing *string
	rows, err := s.db.Query(r.Context(), `SELECT DISTINCT dia_semana,horario_abertura::text,horario_fechamento::text FROM estabelecimento_horarios WHERE estabelecimento_id=$1 ORDER BY dia_semana`, id)
	if err == nil {
		for rows.Next() {
			var day int
			var open, close string
			if rows.Scan(&day, &open, &close) == nil {
				days = append(days, weekdayName(day))
				if opening == nil {
					opening = &open
					closing = &close
				}
			}
		}
		rows.Close()
	}
	criticalItems := make([]string, 0)
	criticalRows, err := s.db.Query(r.Context(), `SELECT nome FROM itens_criticos WHERE estabelecimento_id=$1 ORDER BY id`, id)
	if err == nil {
		for criticalRows.Next() {
			var value string
			if criticalRows.Scan(&value) == nil {
				criticalItems = append(criticalItems, value)
			}
		}
		criticalRows.Close()
	}
	bairroLabel := strings.ReplaceAll(strings.ToLower(neighborhood), "_", " ")
	if len(bairroLabel) > 0 {
		bairroLabel = strings.ToUpper(bairroLabel[:1]) + bairroLabel[1:]
	}
	result = map[string]any{
		"id": id, "nome": name, "documento": document, "tipoNegocio": kind, "responsavel": owner,
		"bairro": neighborhood, "bairroDescricao": bairroLabel, "logradouro": street, "numero": number,
		"complemento": complement, "cep": postalCode, "municipio": municipality, "uf": state, "telefone": phone,
		"ativo": active, "dias": days, "horarioAbertura": opening, "horarioFechamento": closing, "itensCriticos": criticalItems,
		"name": name, "owner": owner, "cnpj": document, "neighborhood": bairroLabel, "street": street,
		"number": number, "type": kind, "days": days, "opening": opening, "closing": closing, "criticalItems": criticalItems,
	}
	writeJSON(w, status, result)
}

func (s *Server) updateEstablishment(w http.ResponseWriter, r *http.Request) {
	user, _ := r.Context().Value(userContextKey{}).(auth.User)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "ID inválido")
		return
	}
	if id != user.EstabelecimentoID {
		writeError(w, r, http.StatusForbidden, "sem permissão para acessar este estabelecimento")
		return
	}
	var req establishmentUpdate
	if !decodeJSON(w, r, &req) {
		writeError(w, r, http.StatusBadRequest, "Verifique os campos preenchidos e tente novamente.")
		return
	}
	name := firstString(req.Nome, req.Name)
	document := firstString(req.Documento, req.CNPJ)
	owner := firstString(req.Responsavel, req.Owner)
	neighborhood := firstString(req.Bairro, req.Neighborhood)
	street := firstString(req.Logradouro, req.Street)
	number := firstString(req.Numero, req.Number)
	kind := firstString(req.TipoNegocio, req.Type)
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível atualizar o estabelecimento.")
		return
	}
	defer tx.Rollback(r.Context())
	_, err = tx.Exec(r.Context(), `
		UPDATE estabelecimento SET
		nome=COALESCE(NULLIF($2,''),nome),documento=COALESCE(NULLIF($3,''),documento),
		responsavel=COALESCE(NULLIF($4,''),responsavel),bairro=COALESCE(NULLIF($5,''),bairro),
		logradouro=COALESCE(NULLIF($6,''),logradouro),numero=COALESCE(NULLIF($7,''),numero),
		complemento=COALESCE($8,complemento),cep=COALESCE($9,cep),municipio=COALESCE(NULLIF($10,''),municipio),
		uf=COALESCE(NULLIF($11,''),uf),telefone=COALESCE($12,telefone),tipo_negocio=COALESCE(NULLIF($13,''),tipo_negocio),
		updated_at=CURRENT_TIMESTAMP WHERE id=$1 AND deleted_at IS NULL
	`, id, nonnull(name), nonnull(document), nonnull(owner), nonnull(neighborhood), nonnull(street), nonnull(number),
		req.Complemento, req.CEP, req.Municipio, req.UF, req.Telefone, kind)
	if err != nil {
		writeError(w, r, http.StatusConflict, "Estes dados já estão registrados no sistema.")
		return
	}
	if days := firstSlice(req.Dias, req.Days); days != nil && len(*days) > 0 {
		_, err = tx.Exec(r.Context(), `DELETE FROM estabelecimento_horarios WHERE estabelecimento_id=$1`, id)
		if err == nil {
			open := firstString(req.HorarioAbertura, req.Opening)
			close := firstString(req.HorarioFechamento, req.Closing)
			for _, day := range *days {
				n := parseWeekday(day)
				if n < 1 {
					continue
				}
				_, err = tx.Exec(r.Context(), `INSERT INTO estabelecimento_horarios(dia_semana,horario_abertura,horario_fechamento,estabelecimento_id) VALUES($1,COALESCE(NULLIF($2,'')::time,'07:30'),COALESCE(NULLIF($3,'')::time,'19:00'),$4)`, n, deref(open), deref(close), id)
				if err != nil {
					break
				}
			}
		}
	}
	if items := firstSlice(req.ItensCriticos, req.CriticalItems); items != nil && err == nil {
		_, err = tx.Exec(r.Context(), `DELETE FROM itens_criticos WHERE estabelecimento_id=$1`, id)
		for _, item := range *items {
			if strings.TrimSpace(item) != "" {
				_, err = tx.Exec(r.Context(), `INSERT INTO itens_criticos(nome,estabelecimento_id) VALUES($1,$2)`, strings.TrimSpace(item), id)
				if err != nil {
					break
				}
			}
		}
	}
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "Não foi possível atualizar o estabelecimento.")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível atualizar o estabelecimento.")
		return
	}
	s.writeEstablishment(w, r, id, http.StatusOK)
}

func firstString(a, b *string) *string {
	if a != nil {
		return a
	}
	return b
}
func firstSlice(a, b *[]string) *[]string {
	if a != nil {
		return a
	}
	return b
}
func nonnull(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}
func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
func weekdayName(day int) string {
	names := []string{"", "Dom", "Seg", "Ter", "Qua", "Qui", "Sex", "Sáb"}
	if day < 1 || day > 7 {
		return strconv.Itoa(day)
	}
	return names[day]
}
func parseWeekday(value string) int {
	v := strings.ToLower(strings.TrimSpace(value))
	if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 7 {
		return n
	}
	for i, prefix := range []string{"dom", "seg", "ter", "qua", "qui", "sex", "sab", "sáb"} {
		if strings.HasPrefix(v, prefix) {
			if prefix == "sáb" {
				return 7
			}
			if prefix == "sab" {
				return 7
			}
			return i + 1
		}
	}
	return 0
}
