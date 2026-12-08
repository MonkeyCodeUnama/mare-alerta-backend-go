package config

import (
	"errors"
	"os"
)

type Config struct {
	Address           string
	DatabaseURL       string
	JWTKey            string
	JWTExpiryMS       int64
	RefreshMS         int64
	CORSOrigins       string
	AdminEmail        string
	AdminPass         string
	EvolutionInstance string
	MLURL             string
	MLAPIKey          string
	UploadsDir        string
	RateCapacity      int
	RateRefill        int
	RateSeconds       int
}

func Load() (Config, error) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	address := os.Getenv("HTTP_ADDR")
	if address == "" {
		address = ":8080"
	}
	jwtKey := os.Getenv("JWT_KEY")
	if jwtKey == "" {
		return Config{}, errors.New("JWT_KEY is required; generate one with: openssl rand -base64 32")
	}
	return Config{
		Address: address, DatabaseURL: databaseURL, JWTKey: jwtKey,
		JWTExpiryMS:       envInt64("JWT_EXPIRATION", 9_000_000),
		RefreshMS:         envInt64("JWT_REFRESH_EXPIRATION", 604_800_000),
		CORSOrigins:       envString("CORS_ALLOWED_ORIGINS", "http://localhost:3000,http://localhost:4321,http://localhost:5173,http://127.0.0.1:4321,http://127.0.0.1:5173"),
		AdminEmail:        os.Getenv("ADMIN_EMAIL"),
		AdminPass:         os.Getenv("ADMIN_PASSWORD"),
		EvolutionInstance: envString("WHATSAPP_INSTANCIA", "marealerta_belem"),
		MLURL:             envString("IA_CHUVA_URL", "http://localhost:8000/v1/predict"),
		MLAPIKey:          os.Getenv("IA_CHUVA_API_KEY"),
		UploadsDir:        envString("UPLOADS_DIR", "/app/uploads/ocorrencias"),
		RateCapacity:      int(envInt64("RATE_LIMIT_CAPACITY", 180)),
		RateRefill:        int(envInt64("RATE_LIMIT_REFILL_TOKENS", 180)),
		RateSeconds:       int(envInt64("RATE_LIMIT_REFILL_DURATION_SECONDS", 60)),
	}, nil
}

func envString(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envInt64(key string, fallback int64) int64 {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	var parsed int64
	for _, r := range value {
		if r < '0' || r > '9' {
			return fallback
		}
		parsed = parsed*10 + int64(r-'0')
	}
	if parsed <= 0 {
		return fallback
	}
	return parsed
}
