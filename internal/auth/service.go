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
	if err := tx.Commit(ctx); err != nil {
		return TokenResponse{}, err
	}
	return s.tokens(User{ID: userID, Email: email, Role: "USER", EstabelecimentoID: establishmentID})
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
