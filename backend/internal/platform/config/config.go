// Package config loads runtime configuration from environment variables.
// Names match .env.example at the repo root.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Env             string // local | staging | production
	Addr            string
	PublicURL       string // PUBLIC_URL: how clients reach this API (used to build the realtime wss:// URL)
	DatabaseURL     string
	LogLevel        string
	ShutdownTimeout time.Duration
	WebAdminDir     string // WEB_ADMIN_DIR: built web-admin to serve on non-API paths; empty serves the API only
	ClientIPHeader  string // CLIENT_IP_HEADER: header the hosting proxy sets to the client address, for rate limits

	S3 S3Config

	JWTIssuer         string
	JWTPrivateKeyFile string
	DevLoginEnabled   bool
	AppleAudiences    []string // APPLE_BUNDLE_IDS: iOS bundle ids + web Services ID
	GoogleAudiences   []string // GOOGLE_CLIENT_IDS: iOS, Android and web OAuth client ids
}

type S3Config struct {
	Endpoint       string
	Region         string
	AccessKey      string
	SecretKey      string
	BucketAssets   string
	BucketMedia    string
	BucketClips    string
	ForcePathStyle bool
}

// Load reads configuration from the environment and validates it.
func Load() (Config, error) {
	c := Config{
		Env:             str("APP_ENV", "local"),
		Addr:            str("API_ADDR", ":8080"),
		PublicURL:       str("PUBLIC_URL", "http://localhost:8080"),
		DatabaseURL:     os.Getenv("DATABASE_URL"),
		LogLevel:        str("LOG_LEVEL", "info"),
		ShutdownTimeout: dur("SHUTDOWN_TIMEOUT", 15*time.Second),
		WebAdminDir:     os.Getenv("WEB_ADMIN_DIR"),
		ClientIPHeader:  strings.TrimSpace(os.Getenv("CLIENT_IP_HEADER")),
		S3: S3Config{
			Endpoint:       os.Getenv("S3_ENDPOINT"),
			Region:         str("S3_REGION", "us-east-1"),
			AccessKey:      os.Getenv("S3_ACCESS_KEY"),
			SecretKey:      os.Getenv("S3_SECRET_KEY"),
			BucketAssets:   str("S3_BUCKET_ASSETS", "cityrace-assets"),
			BucketMedia:    str("S3_BUCKET_MEDIA", "cityrace-media"),
			BucketClips:    str("S3_BUCKET_CLIPS", "cityrace-clips"),
			ForcePathStyle: boolean("S3_FORCE_PATH_STYLE", false),
		},
		JWTIssuer:         str("JWT_ISSUER", "cityrace-local"),
		JWTPrivateKeyFile: os.Getenv("JWT_PRIVATE_KEY_FILE"),
		DevLoginEnabled:   boolean("AUTH_DEV_LOGIN_ENABLED", false),
		AppleAudiences:    list("APPLE_BUNDLE_IDS"),
		GoogleAudiences:   list("GOOGLE_CLIENT_IDS"),
	}
	return c, c.validate()
}

func (c Config) validate() error {
	var errs []error
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	switch c.Env {
	case "local", "staging", "production":
	default:
		errs = append(errs, fmt.Errorf("APP_ENV must be local, staging or production, got %q", c.Env))
	}
	if c.Env != "local" && c.JWTPrivateKeyFile == "" {
		errs = append(errs, errors.New("JWT_PRIVATE_KEY_FILE is required outside APP_ENV=local"))
	}
	if c.DevLoginEnabled && c.Env != "local" {
		errs = append(errs, errors.New("AUTH_DEV_LOGIN_ENABLED is only allowed when APP_ENV=local"))
	}
	return errors.Join(errs...)
}

func str(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func list(key string) []string {
	var out []string
	for _, v := range strings.Split(os.Getenv(key), ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func boolean(key string, def bool) bool {
	v, err := strconv.ParseBool(os.Getenv(key))
	if err != nil {
		return def
	}
	return v
}

func dur(key string, def time.Duration) time.Duration {
	v, err := time.ParseDuration(os.Getenv(key))
	if err != nil {
		return def
	}
	return v
}
