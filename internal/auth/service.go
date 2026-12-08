package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

type Service struct {
	db      *pgxpool.Pool
	key     []byte
	access  time.Duration
	refresh time.Duration
}

type User struct {
	ID                int64  `json:"id"`
	Email             string `json:"email"`
	Role              string `json:"role"`
	EstabelecimentoID int64  `json:"estabelecimentoId"`
}

type TokenResponse struct {
	Token             string `json:"token"`
	RefreshToken      string `json:"refreshToken"`
	Tipo              string `json:"tipo"`
	ExpiraEm          int64  `json:"expiraEm"`
	EstabelecimentoID int64  `json:"estabelecimentoId"`
	Email             string `json:"email"`
	Role              string `json:"role"`
}

func NewService(db *pgxpool.Pool, encodedKey string, accessMS, refreshMS int64) (*Service, error) {
	key, err := base64.StdEncoding.DecodeString(encodedKey)
	if err != nil || len(key) < 32 {
		return nil, errors.New("JWT_KEY must be base64 encoding at least 32 bytes")
	}
	return &Service{db: db, key: key, access: time.Duration(accessMS) * time.Millisecond, refresh: time.Duration(refreshMS) * time.Millisecond}, nil
}

func (s *Service) Login(ctx context.Context, email, password string) (TokenResponse, error) {
	return s.authenticate(ctx, strings.ToLower(strings.TrimSpace(email)), password)
}

func (s *Service) authenticate(ctx context.Context, email, password string) (TokenResponse, error) {
	var user User
	var hash string
	var establishmentActive bool
	err := s.db.QueryRow(ctx, `
		SELECT u.id, u.email, u.senha, u.role, u.estabelecimento_id, e.ativo
		FROM usuario u JOIN estabelecimento e ON e.id = u.estabelecimento_id
		WHERE lower(u.email) = lower($1) AND u.deleted_at IS NULL AND e.deleted_at IS NULL
	`, email).Scan(&user.ID, &user.Email, &hash, &user.Role, &user.EstabelecimentoID, &establishmentActive)
	if err != nil || !establishmentActive || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return TokenResponse{}, ErrUnauthorized
	}
	return s.tokens(user)
}

func (s *Service) Register(ctx context.Context, req RegisterRequest) (TokenResponse, error) {
	email := strings.ToLower(strings.TrimSpace(req.Email))
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Senha), bcrypt.DefaultCost)
	if err != nil {
		return TokenResponse{}, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return TokenResponse{}, err
	}
	defer tx.Rollback(ctx)
	var establishmentID int64
	est := req.Estabelecimento
	err = tx.QueryRow(ctx, `
		INSERT INTO estabelecimento (nome, documento, tipo_negocio, responsavel, bairro, logradouro, numero, complemento, cep, municipio, uf, telefone)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id
	`, est.Nome, nullable(est.Documento), defaultString(est.TipoNegocio, "OUTROS"),
		defaultString(est.Responsavel, "Não informado"), defaultString(est.Bairro, "MARCO"),
		defaultString(est.Logradouro, "Não informado"), defaultString(est.Numero, "S/N"),
		nullable(est.Complemento), nullable(est.CEP), defaultString(est.Municipio, "Belém"),
		defaultString(est.UF, "PA"), nullable(est.Telefone)).Scan(&establishmentID)
	if err != nil {
		if isConflict(err) {
			return TokenResponse{}, ErrConflict
		}
		return TokenResponse{}, err
	}
	var userID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO usuario (email, senha, role, estabelecimento_id) VALUES ($1,$2,'USER',$3) RETURNING id
	`, email, string(hash), establishmentID).Scan(&userID)
	if err != nil {
		if isConflict(err) {
			return TokenResponse{}, ErrConflict
		}
		return TokenResponse{}, err
	}
	if err := insertDefaultChecklist(ctx, tx, establishmentID, est.TipoNegocio); err != nil {
		return TokenResponse{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return TokenResponse{}, err
	}
	return s.tokens(User{ID: userID, Email: email, Role: "USER", EstabelecimentoID: establishmentID})
}

type ChecklistTemplate struct {
	Title, Description, Category, Priority string
	Order                                  int
}

func insertDefaultChecklist(ctx context.Context, tx pgx.Tx, establishmentID int64, businessType string) error {
	for _, item := range DefaultChecklistTemplates(businessType) {
		if _, err := tx.Exec(ctx, `
			INSERT INTO itens_checklist(estabelecimento_id,titulo,descricao,categoria,status,prioridade,ordem)
			VALUES($1,$2,$3,$4,'PENDENTE',$5,$6)
		`, establishmentID, item.Title, item.Description, item.Category, item.Priority, item.Order); err != nil {
			return err
		}
	}
	return nil
}

func DefaultChecklistTemplates(businessType string) []ChecklistTemplate {
	item := func(title, description, category, priority string, order int) ChecklistTemplate {
		return ChecklistTemplate{Title: title, Description: description, Category: category, Priority: priority, Order: order}
	}
	switch strings.ToUpper(strings.TrimSpace(businessType)) {
	case "MERCADO", "VAREJO":
		return []ChecklistTemplate{
			item("Elevar freezers e refrigeradores", "Subir equipamentos refrigerados sobre paletes ou suportes de pelo menos 30 a 40cm do chão.", "EQUIPAMENTOS", "ALTA", 1),
			item("Remover mercadorias das prateleiras baixas", "Subir sacarias de grãos, farináceos e caixas de papelão para níveis acima de 60cm.", "ESTOQUE", "ALTA", 2),
			item("Desligar disjuntores de circuitos baixos", "Desenergizar tomadas e circuitos próximos ao solo no painel elétrico principal.", "SEGURANCA", "ALTA", 3),
			item("Instalar comportas de contenção nas portas", "Fixar chapas metálicas ou barreiras com vedação de borracha nas entradas.", "INFRAESTRUTURA", "MEDIA", 4),
			item("Realizar backup do PDV e arquivar documentos", "Salvar dados fiscais do sistema e guardar documentos fiscais em local elevado ou nuvem.", "ADMINISTRATIVO", "MEDIA", 5),
		}
	case "PADARIA":
		return []ChecklistTemplate{
			item("Elevar sacarias de farinha e insumos secos", "Armazenar farinha de trigo, sal e açúcar sobre estrados de pelo menos 50cm.", "ESTOQUE", "ALTA", 1),
			item("Desconectar fornos e masseiras industriais", "Desligar e isolar conexões elétricas de motores de misturadores e fornos industriais.", "EQUIPAMENTOS", "ALTA", 2),
			item("Bloquear registro central de gás GLP", "Fechar a válvula da bateria de cilindros de gás para prevenir acidentes durante enchentes.", "SEGURANCA", "ALTA", 3),
			item("Proteger vitrines e balcões de atendimento", "Instalar barreiras de contenção nas portas frontais e elevar balcões refrigerados.", "INFRAESTRUTURA", "MEDIA", 4),
		}
	case "FARMACIA":
		return []ChecklistTemplate{
			item("Realocar medicamentos das gavetas e prateleiras baixas", "Transferir medicamentos controlados e termolábeis para prateleiras superiores.", "ESTOQUE", "ALTA", 1),
			item("Proteger refrigerador de vacinas e termolábeis", "Assegurar nobreak elevado e vedação da porta para manter temperatura controlada.", "EQUIPAMENTOS", "ALTA", 2),
			item("Proteger livros de registro e receitas retidas", "Guardar receituários e documentações sanitárias em caixas plásticas herméticas no alto.", "ADMINISTRATIVO", "ALTA", 3),
			item("Desconectar computadores e nobreaks de solo", "Elevar CPUs, servidores de retaguarda e nobreaks para cima de mesas.", "TI", "MEDIA", 4),
		}
	case "RESTAURANTE", "LANCHONETE", "ALIMENTACAO":
		return []ChecklistTemplate{
			item("Trancar câmaras frias e proteger motores de solo", "Trancar portas frigoríficas e elevar motores ou condensadoras instalados no térreo.", "EQUIPAMENTOS", "ALTA", 1),
			item("Vedar ralos de chão e caixas de gordura", "Instalar tampões herméticos nos ralos para impedir refluxo de esgoto durante a maré alta.", "INFRAESTRUTURA", "ALTA", 2),
			item("Suspender mesas, cadeiras e estoque seco", "Empilhar cadeiras e elevar caixas de bebidas e mantimentos secos.", "ESTOQUE", "MEDIA", 3),
			item("Fechar válvula principal de gás industrial", "Interromper o fornecimento de gás para evitar vazamentos na área de cocção.", "SEGURANCA", "ALTA", 4),
		}
	case "OFICINA":
		return []ChecklistTemplate{
			item("Elevar veículos e peças nos elevadores", "Subir elevadores automotivos com veículos e motores em manutenção acima de 1 metro.", "EQUIPAMENTOS", "ALTA", 1),
			item("Lacrar e elevar tambores de óleo e solventes", "Fechar recipientes de fluidos, graxas e solventes para evitar contaminação da água.", "MEIO_AMBIENTE", "ALTA", 2),
			item("Recolher ferramentas pneumáticas e elétricas", "Armazenar ferramentas elétricas e equipamentos de diagnóstico em prateleiras superiores.", "ESTOQUE", "MEDIA", 3),
		}
	case "SALAO_BELEZA", "BELEZA":
		return []ChecklistTemplate{
			item("Desconectar secadores, pranchas e autoclaves", "Remover plugues de tomadas baixas e apoiar aparelhos elétricos em bancadas superiores.", "EQUIPAMENTOS", "ALTA", 1),
			item("Elevar cosméticos e produtos químicos", "Guardar tinturas, pós descolorantes e químicos em armários aéreos.", "ESTOQUE", "MEDIA", 2),
			item("Proteger bases de cadeiras hidráulicas e lavatórios", "Colocar capas protetoras plásticas e vedar ralos dos lavatórios.", "INFRAESTRUTURA", "MEDIA", 3),
		}
	default:
		return []ChecklistTemplate{
			item("Instalar barreiras de contenção nas entradas", "Posicionar comportas ou sacos de contenção para retardar invasão da maré.", "INFRAESTRUTURA", "ALTA", 1),
			item("Elevar equipamentos eletrônicos e computadores", "Retirar nobreaks, cabos e fiações de áreas suscetíveis ao alagamento.", "TI", "ALTA", 2),
			item("Desligar disjuntor de energia geral", "Cortar fornecimento elétrico de pavimentos inundáveis antes do horário de pico da maré.", "SEGURANCA", "ALTA", 3),
			item("Acondicionar documentos e valores em local estanque", "Guardar contratos, notas fiscais e valores em recipientes impermeáveis em nível elevado.", "ADMINISTRATIVO", "MEDIA", 4),
		}
	}
}

func (s *Service) EmailAvailable(ctx context.Context, email string) (bool, error) {
	var exists bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM usuario WHERE lower(email)=lower($1) AND deleted_at IS NULL)`, strings.TrimSpace(email)).Scan(&exists)
	return !exists, err
}

func (s *Service) BootstrapAdmin(ctx context.Context, email, password string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || password == "" {
		return nil
	}
	var userID int64
	err := s.db.QueryRow(ctx, `SELECT id FROM usuario WHERE lower(email)=lower($1) AND deleted_at IS NULL`, email).Scan(&userID)
	if err == nil {
		_, err = s.db.Exec(ctx, `UPDATE usuario SET role='ADMIN' WHERE id=$1 AND role<>'ADMIN'`, userID)
		return err
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var establishmentID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO estabelecimento(nome,tipo_negocio,responsavel,bairro,logradouro,numero,municipio,uf,ativo)
		VALUES('Central Maré Alerta','OUTROS','Administrador do Sistema','CAMPINA','Centro Operacional','S/N','Belém','PA',TRUE)
		RETURNING id
	`).Scan(&establishmentID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO usuario(email,senha,role,estabelecimento_id) VALUES($1,$2,'ADMIN',$3)`, email, string(hash), establishmentID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) Refresh(ctx context.Context, token string) (TokenResponse, error) {
	claims := jwt.MapClaims{}
	parsed, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		if t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
			return nil, ErrUnauthorized
		}
		return s.key, nil
	})
	if err != nil || !parsed.Valid || claims["type"] != "REFRESH" {
		return TokenResponse{}, ErrUnauthorized
	}
	email, _ := claims["sub"].(string)
	return s.loadByEmail(ctx, email)
}

func (s *Service) loadByEmail(ctx context.Context, email string) (TokenResponse, error) {
	var user User
	var active bool
	err := s.db.QueryRow(ctx, `
		SELECT u.id,u.email,u.role,u.estabelecimento_id,e.ativo
		FROM usuario u JOIN estabelecimento e ON e.id=u.estabelecimento_id
		WHERE lower(u.email)=lower($1) AND u.deleted_at IS NULL AND e.deleted_at IS NULL
	`, email).Scan(&user.ID, &user.Email, &user.Role, &user.EstabelecimentoID, &active)
	if err != nil || !active {
		return TokenResponse{}, ErrUnauthorized
	}
	return s.tokens(user)
}

func (s *Service) UserFromToken(ctx context.Context, token string) (User, error) {
	claims := jwt.MapClaims{}
	parsed, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		if t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
			return nil, ErrUnauthorized
		}
		return s.key, nil
	})
	if err != nil || !parsed.Valid || (claims["type"] != nil && claims["type"] != "ACCESS") {
		return User{}, ErrUnauthorized
	}
	email, _ := claims["sub"].(string)
	var user User
	err = s.db.QueryRow(ctx, `
		SELECT u.id,u.email,u.role,u.estabelecimento_id FROM usuario u
		JOIN estabelecimento e ON e.id=u.estabelecimento_id
		WHERE lower(u.email)=lower($1) AND u.deleted_at IS NULL AND e.deleted_at IS NULL AND e.ativo=TRUE
	`, email).Scan(&user.ID, &user.Email, &user.Role, &user.EstabelecimentoID)
	if err != nil {
		return User{}, ErrUnauthorized
	}
	return user, nil
}

func (s *Service) tokens(user User) (TokenResponse, error) {
	access, err := s.createToken(user.Email, "ACCESS", s.access)
	if err != nil {
		return TokenResponse{}, err
	}
	refresh, err := s.createToken(user.Email, "REFRESH", s.refresh)
	if err != nil {
		return TokenResponse{}, err
	}
	return TokenResponse{Token: access, RefreshToken: refresh, Tipo: "Bearer", ExpiraEm: int64(s.access.Seconds()), EstabelecimentoID: user.EstabelecimentoID, Email: user.Email, Role: user.Role}, nil
}

func (s *Service) createToken(email, kind string, ttl time.Duration) (string, error) {
	now := time.Now()
	return jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": email, "type": kind, "iat": now.Unix(), "exp": now.Add(ttl).Unix(),
	}).SignedString(s.key)
}

var (
	ErrUnauthorized = errors.New("E-mail ou senha incorretos. Confira os dados e tente novamente.")
	ErrConflict     = errors.New("Este e-mail já está cadastrado. Faça login ou utilize outro endereço.")
)

type RegisterRequest struct {
	Email           string               `json:"email"`
	Senha           string               `json:"senha"`
	Estabelecimento EstablishmentRequest `json:"estabelecimento"`
}

type EstablishmentRequest struct {
	Nome        string `json:"nome"`
	Documento   string `json:"documento"`
	TipoNegocio string `json:"tipoNegocio"`
	Responsavel string `json:"responsavel"`
	Bairro      string `json:"bairro"`
	Logradouro  string `json:"logradouro"`
	Numero      string `json:"numero"`
	Complemento string `json:"complemento"`
	CEP         string `json:"cep"`
	Municipio   string `json:"municipio"`
	UF          string `json:"uf"`
	Telefone    string `json:"telefone"`
}

func nullable(v string) any {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return v
}

func defaultString(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

func isConflict(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
