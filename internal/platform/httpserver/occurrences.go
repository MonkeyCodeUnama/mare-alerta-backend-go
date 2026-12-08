package httpserver

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/MonkeyCodeUnama/mare-alerta-backend-go/internal/auth"
)

type occurrenceRequest struct {
	EstabelecimentoID     *int64   `json:"estabelecimentoId"`
	Titulo                *string  `json:"titulo"`
	Descricao             *string  `json:"descricao"`
	Status                string   `json:"status"`
	NivelAlagamento       *string  `json:"nivelAlagamento"`
	DataOcorrencia        string   `json:"dataOcorrencia"`
	HoraInicio            string   `json:"horaInicio"`
	HoraFim               *string  `json:"horaFim"`
	FaixaLaminaAgua       *string  `json:"faixaLaminaAgua"`
	CategoriasDano        *string  `json:"categoriasDano"`
	ValorEstimadoPrejuizo *float64 `json:"valorEstimadoPrejuizo"`
	HorasFechado          *int     `json:"horasFechado"`
	TamanhoEquipe         *int     `json:"tamanhoEquipe"`
}

type occurrencePhoto struct {
	ID           int64     `json:"id"`
	NomeArquivo  string    `json:"nomeArquivo"`
	URLFoto      string    `json:"urlFoto"`
	TamanhoBytes int64     `json:"tamanhoBytes"`
	ContentType  string    `json:"contentType"`
	CreatedAt    time.Time `json:"createdAt"`
}

type occurrence struct {
	ID                    int64             `json:"id"`
	Protocolo             string            `json:"protocolo"`
	EstabelecimentoID     *int64            `json:"estabelecimentoId"`
	EstabelecimentoNome   *string           `json:"estabelecimentoNome"`
	Titulo                *string           `json:"titulo"`
	Descricao             *string           `json:"descricao"`
	Status                string            `json:"status"`
	NivelAlagamento       *string           `json:"nivelAlagamento"`
	DataOcorrencia        string            `json:"dataOcorrencia"`
	HoraInicio            string            `json:"horaInicio"`
	HoraFim               *string           `json:"horaFim"`
	FaixaLaminaAgua       *string           `json:"faixaLaminaAgua"`
	CategoriasDano        *string           `json:"categoriasDano"`
	ValorEstimadoPrejuizo *float64          `json:"valorEstimadoPrejuizo"`
	HorasFechado          *int              `json:"horasFechado"`
	TamanhoEquipe         *int              `json:"tamanhoEquipe"`
	CreatedAt             time.Time         `json:"createdAt"`
	UpdatedAt             *time.Time        `json:"updatedAt"`
	Fotos                 []occurrencePhoto `json:"fotos"`
}

func (s *Server) createOccurrence(w http.ResponseWriter, r *http.Request) {
	user, _ := r.Context().Value(userContextKey{}).(auth.User)
	var req occurrenceRequest
	if !decodeJSON(w, r, &req) {
		writeError(w, r, http.StatusBadRequest, "Verifique os campos preenchidos e tente novamente.")
		return
	}
	var err error
	date := time.Now()
	if req.DataOcorrencia != "" {
		date, err = time.Parse("2006-01-02", req.DataOcorrencia)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "Data da ocorrência inválida")
			return
		}
	}
	at := time.Now()
	if req.HoraInicio != "" {
		at, err = time.Parse("15:04:05", req.HoraInicio)
		if err != nil {
			at, err = time.Parse("15:04", req.HoraInicio)
		}
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "Hora de início inválida")
			return
		}
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível registrar ocorrência.")
		return
	}
	defer tx.Rollback(r.Context())
	_, err = tx.Exec(r.Context(), `SELECT id FROM estabelecimento WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, user.EstabelecimentoID)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, "usuário não possui estabelecimento vinculado")
		return
	}
	var count int64
	if err = tx.QueryRow(r.Context(), `SELECT count(*) FROM ocorrencias WHERE estabelecimento_id=$1`, user.EstabelecimentoID).Scan(&count); err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível registrar ocorrência.")
		return
	}
	protocol := fmt.Sprintf("OC-%d-%d", user.EstabelecimentoID, count+1)
	status := req.Status
	if status == "" {
		status = "RASCUNHO"
	}
	var result occurrence
	err = tx.QueryRow(r.Context(), `
		INSERT INTO ocorrencias(protocolo,estabelecimento_id,titulo,descricao,status,nivel_alagamento,data_ocorrencia,hora_inicio,hora_fim,faixa_lamina_agua,categorias_dano,valor_estimado_prejuizo,horas_fechado,tamanho_equipe)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		RETURNING id,protocolo,estabelecimento_id,titulo,descricao,status,nivel_alagamento,data_ocorrencia::text,hora_inicio::text,hora_fim::text,faixa_lamina_agua,categorias_dano,valor_estimado_prejuizo,horas_fechado,tamanho_equipe,created_at,updated_at
	`, protocol, user.EstabelecimentoID, req.Titulo, req.Descricao, status, req.NivelAlagamento, date, at, req.HoraFim, req.FaixaLaminaAgua, req.CategoriasDano, req.ValorEstimadoPrejuizo, req.HorasFechado, req.TamanhoEquipe).Scan(
		&result.ID, &result.Protocolo, &result.EstabelecimentoID, &result.Titulo, &result.Descricao, &result.Status, &result.NivelAlagamento, &result.DataOcorrencia, &result.HoraInicio, &result.HoraFim, &result.FaixaLaminaAgua, &result.CategoriasDano, &result.ValorEstimadoPrejuizo, &result.HorasFechado, &result.TamanhoEquipe, &result.CreatedAt, &result.UpdatedAt)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "Não foi possível registrar ocorrência.")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível registrar ocorrência.")
		return
	}
	result.EstabelecimentoID = &user.EstabelecimentoID
	result.Fotos = []occurrencePhoto{}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) listOccurrences(w http.ResponseWriter, r *http.Request) {
	user, _ := r.Context().Value(userContextKey{}).(auth.User)
	status := r.URL.Query().Get("status")
	rows, err := s.db.Query(r.Context(), `
		SELECT o.id,o.protocolo,o.estabelecimento_id,e.nome,o.titulo,o.descricao,o.status,o.nivel_alagamento,o.data_ocorrencia::text,o.hora_inicio::text,o.hora_fim::text,o.faixa_lamina_agua,o.categorias_dano,o.valor_estimado_prejuizo,o.horas_fechado,o.tamanho_equipe,o.created_at,o.updated_at
		FROM ocorrencias o LEFT JOIN estabelecimento e ON e.id=o.estabelecimento_id
		WHERE o.estabelecimento_id=$1 AND ($2='' OR o.status=$2)
		ORDER BY o.data_ocorrencia DESC,o.hora_inicio DESC
	`, user.EstabelecimentoID, status)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível listar ocorrências.")
		return
	}
	defer rows.Close()
	items := make([]occurrence, 0)
	for rows.Next() {
		item, err := scanOccurrence(rows)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, "Não foi possível listar ocorrências.")
			return
		}
		item.Fotos = s.photos(r, item.ID)
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, items)
}

type occurrenceScanner interface{ Scan(...any) error }

func scanOccurrence(row occurrenceScanner) (occurrence, error) {
	var item occurrence
	err := row.Scan(&item.ID, &item.Protocolo, &item.EstabelecimentoID, &item.EstabelecimentoNome, &item.Titulo, &item.Descricao, &item.Status, &item.NivelAlagamento, &item.DataOcorrencia, &item.HoraInicio, &item.HoraFim, &item.FaixaLaminaAgua, &item.CategoriasDano, &item.ValorEstimadoPrejuizo, &item.HorasFechado, &item.TamanhoEquipe, &item.CreatedAt, &item.UpdatedAt)
	return item, err
}

func (s *Server) getOccurrence(w http.ResponseWriter, r *http.Request) {
	user, _ := r.Context().Value(userContextKey{}).(auth.User)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "ID inválido")
		return
	}
	item, err := s.loadOccurrence(r, id)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "ocorrência não encontrada")
		return
	}
	if item.EstabelecimentoID == nil || *item.EstabelecimentoID != user.EstabelecimentoID {
		writeError(w, r, http.StatusForbidden, "usuário não autorizado a visualizar esta ocorrência")
		return
	}
	item.Fotos = s.photos(r, id)
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) getOccurrenceByProtocol(w http.ResponseWriter, r *http.Request) {
	var id int64
	err := s.db.QueryRow(r.Context(), `SELECT id FROM ocorrencias WHERE protocolo=$1`, r.PathValue("protocolo")).Scan(&id)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "ocorrência não encontrada")
		return
	}
	item, err := s.loadOccurrence(r, id)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "ocorrência não encontrada")
		return
	}
	item.Fotos = s.photos(r, id)
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) loadOccurrence(r *http.Request, id int64) (occurrence, error) {
	return scanOccurrence(s.db.QueryRow(r.Context(), `
		SELECT o.id,o.protocolo,o.estabelecimento_id,e.nome,o.titulo,o.descricao,o.status,o.nivel_alagamento,o.data_ocorrencia::text,o.hora_inicio::text,o.hora_fim::text,o.faixa_lamina_agua,o.categorias_dano,o.valor_estimado_prejuizo,o.horas_fechado,o.tamanho_equipe,o.created_at,o.updated_at
		FROM ocorrencias o LEFT JOIN estabelecimento e ON e.id=o.estabelecimento_id WHERE o.id=$1
	`, id))
}

func (s *Server) photos(r *http.Request, occurrenceID int64) []occurrencePhoto {
	rows, err := s.db.Query(r.Context(), `SELECT id,nome_arquivo,url_foto,tamanho_bytes,COALESCE(content_type,''),created_at FROM ocorrencia_fotos WHERE ocorrencia_id=$1 ORDER BY created_at`, occurrenceID)
	if err != nil {
		return []occurrencePhoto{}
	}
	defer rows.Close()
	items := make([]occurrencePhoto, 0)
	for rows.Next() {
		var item occurrencePhoto
		if rows.Scan(&item.ID, &item.NomeArquivo, &item.URLFoto, &item.TamanhoBytes, &item.ContentType, &item.CreatedAt) == nil {
			items = append(items, item)
		}
	}
	return items
}

func (s *Server) uploadOccurrencePhoto(w http.ResponseWriter, r *http.Request) {
	user, _ := r.Context().Value(userContextKey{}).(auth.User)
	id, err := strconv.ParseInt(r.PathValue("ocorrenciaId"), 10, 64)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "ID inválido")
		return
	}
	item, err := s.loadOccurrence(r, id)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "ocorrência não encontrada")
		return
	}
	if item.EstabelecimentoID == nil || *item.EstabelecimentoID != user.EstabelecimentoID {
		writeError(w, r, http.StatusForbidden, "usuário não autorizado a anexar foto nesta ocorrência")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 12<<20)
	if err := r.ParseMultipartForm(12 << 20); err != nil {
		writeError(w, r, http.StatusBadRequest, "arquivo de foto inválido ou muito grande")
		return
	}
	file, header, err := r.FormFile("arquivo")
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "arquivo de foto inválido ou vazio")
		return
	}
	defer file.Close()
	if header.Size == 0 {
		writeError(w, r, http.StatusBadRequest, "arquivo de foto inválido ou vazio")
		return
	}
	contentType := header.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível armazenar a foto.")
		return
	}
	name := hex.EncodeToString(random) + filepath.Ext(filepath.Base(header.Filename))
	if err := os.MkdirAll(s.cfg.UploadsDir, 0750); err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível armazenar a foto.")
		return
	}
	target := filepath.Join(s.cfg.UploadsDir, name)
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0640)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível armazenar a foto.")
		return
	}
	size, copyErr := io.Copy(out, file)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(target)
		writeError(w, r, http.StatusInternalServerError, "Não foi possível armazenar a foto.")
		return
	}
	url := "/uploads/ocorrencias/" + name
	var photo occurrencePhoto
	err = s.db.QueryRow(r.Context(), `INSERT INTO ocorrencia_fotos(ocorrencia_id,nome_arquivo,url_foto,tamanho_bytes,content_type) VALUES($1,$2,$3,$4,$5) RETURNING id,nome_arquivo,url_foto,tamanho_bytes,content_type,created_at`, id, header.Filename, url, size, contentType).Scan(&photo.ID, &photo.NomeArquivo, &photo.URLFoto, &photo.TamanhoBytes, &photo.ContentType, &photo.CreatedAt)
	if err != nil {
		_ = os.Remove(target)
		writeError(w, r, http.StatusInternalServerError, "Não foi possível registrar a foto.")
		return
	}
	writeJSON(w, http.StatusCreated, photo)
}

func (s *Server) getOccurrencePhoto(w http.ResponseWriter, r *http.Request) {
	user, _ := r.Context().Value(userContextKey{}).(auth.User)
	occID, err1 := strconv.ParseInt(r.PathValue("ocorrenciaId"), 10, 64)
	photoID, err2 := strconv.ParseInt(r.PathValue("fotoId"), 10, 64)
	if err1 != nil || err2 != nil {
		writeError(w, r, http.StatusBadRequest, "ID inválido")
		return
	}
	var establishmentID int64
	var fileURL, contentType string
	err := s.db.QueryRow(r.Context(), `SELECT o.estabelecimento_id,f.url_foto,COALESCE(f.content_type,'application/octet-stream') FROM ocorrencia_fotos f JOIN ocorrencias o ON o.id=f.ocorrencia_id WHERE f.id=$1 AND o.id=$2`, photoID, occID).Scan(&establishmentID, &fileURL, &contentType)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "Foto não encontrada")
		return
	}
	if establishmentID != user.EstabelecimentoID {
		writeError(w, r, http.StatusForbidden, "usuário não autorizado a visualizar esta ocorrência")
		return
	}
	s.serveFileURL(w, r, fileURL, contentType)
}

func (s *Server) serveUpload(w http.ResponseWriter, r *http.Request) {
	rel := filepath.Clean(filepath.FromSlash(r.PathValue("path")))
	root := filepath.Clean(s.cfg.UploadsDir)
	path := filepath.Join(filepath.Dir(root), rel)
	absRoot, err := filepath.Abs(filepath.Dir(root))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	absPath, err := filepath.Abs(path)
	if err != nil || !strings.HasPrefix(absPath, absRoot+string(os.PathSeparator)) {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, absPath)
}

func (s *Server) serveFileURL(w http.ResponseWriter, r *http.Request, rawURL, contentType string) {
	clean := filepath.Clean(filepath.FromSlash(strings.TrimPrefix(rawURL, "/uploads/")))
	root := filepath.Clean(filepath.Dir(s.cfg.UploadsDir))
	path := filepath.Join(root, clean)
	absRoot, _ := filepath.Abs(root)
	absPath, err := filepath.Abs(path)
	if err != nil || !strings.HasPrefix(absPath, absRoot+string(os.PathSeparator)) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentType)
	http.ServeFile(w, r, absPath)
}
