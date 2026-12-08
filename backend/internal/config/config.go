// Package config loads settings from environment variables with dev defaults.
package config

import (
	"encoding/hex"
	"fmt"
	"log"
	"os"
)

// Config is the backend configuration.
type Config struct {
	Mode           string // dev | fabric
	HTTPAddr       string
	DatabaseURL    string
	MinioEndpoint  string
	MinioAccessKey string
	MinioSecretKey string
	MinioBucket    string
	MinioSSL       bool
	JWTSecret      []byte
	MasterKey      []byte
	FrontendDir    string
	SampleDir      string
	FabricChannel  string
	FabricCC       string
	FabricIDDir    string
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// Load reads the configuration.
func Load() (*Config, error) {
	c := &Config{
		Mode:           env("PS_MODE", "dev"),
		HTTPAddr:       env("PS_HTTP_ADDR", ":8080"),
		DatabaseURL:    env("PS_DATABASE_URL", "postgres://paperseal:paperseal@localhost:5433/paperseal?sslmode=disable"),
		MinioEndpoint:  env("PS_MINIO_ENDPOINT", "localhost:9000"),
		MinioAccessKey: env("PS_MINIO_ACCESS_KEY", "paperseal"),
		MinioSecretKey: env("PS_MINIO_SECRET_KEY", "paperseal-secret"),
		MinioBucket:    env("PS_MINIO_BUCKET", "paperseal"),
		MinioSSL:       env("PS_MINIO_SSL", "false") == "true",
		JWTSecret:      []byte(os.Getenv("PS_JWT_SECRET")),
		FrontendDir:    env("PS_FRONTEND_DIR", "../frontend"),
		SampleDir:      env("PS_SAMPLE_DIR", "../scripts/data"),
		FabricChannel:  env("PS_FABRIC_CHANNEL", "mychannel"),
		FabricCC:       env("PS_FABRIC_CHAINCODE", "paperseal"),
		FabricIDDir:    env("PS_FABRIC_ID_DIR", "../network/identities"),
	}
	if c.Mode != "dev" && c.Mode != "fabric" {
		return nil, fmt.Errorf("PS_MODE must be dev or fabric")
	}
	mkHex := os.Getenv("PS_MASTER_KEY")
	// Built-in secrets are only acceptable for the local dev ledger demo.
	if len(c.JWTSecret) == 0 || mkHex == "" {
		if c.Mode != "dev" {
			return nil, fmt.Errorf("PS_JWT_SECRET and PS_MASTER_KEY must be set in %s mode", c.Mode)
		}
		log.Printf("WARNING: using built-in development secrets; set PS_JWT_SECRET and PS_MASTER_KEY for any real deployment")
		if len(c.JWTSecret) == 0 {
			c.JWTSecret = []byte("dev-only-secret-change-me-0123456789")
		}
		if mkHex == "" {
			mkHex = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
		}
	}
	if len(c.JWTSecret) < 32 {
		return nil, fmt.Errorf("PS_JWT_SECRET must be at least 32 bytes")
	}
	mk, err := hex.DecodeString(mkHex)
	if err != nil || len(mk) != 32 {
		return nil, fmt.Errorf("PS_MASTER_KEY must be 64 hex chars")
	}
	c.MasterKey = mk
	return c, nil
}
