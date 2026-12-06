package config

import (
	"os"
)

type Config struct {
	Addr string
	// CertFile/KeyFile: when both are set the panel serves HTTPS directly
	// (PFG-style: no reverse proxy in front). Leave empty for plain HTTP.
	CertFile string
	KeyFile  string
	// WebDir is the static frontend directory served by the panel itself.
	WebDir      string
	DBType      string
	DBPath      string
	DatabaseURL string
	JWTSecret   string
	LogDir      string
	// GeoIPCountryDB is the country database used to detect where nodes are.
	// Empty: the panel downloads DB-IP's free database next to the database
	// and refreshes it monthly. A path: the admin's own file, used as is.
	// "off": no detection.
	GeoIPCountryDB string
}

func FromEnv() Config {
	cfg := Config{
		Addr:        getEnv("SERVER_ADDR", ":6365"),
		DBType:      getEnv("DB_TYPE", "sqlite"),
		DBPath:      getEnv("DB_PATH", "/app/data/Elyra-Panel.db"),
		DatabaseURL: getEnv("DATABASE_URL", ""),
		JWTSecret:   getEnv("JWT_SECRET", ""),
		LogDir:      getEnv("LOG_DIR", "/app/logs"),
		CertFile:    getEnv("SERVER_CERT_FILE", ""),
		KeyFile:     getEnv("SERVER_KEY_FILE", ""),
		WebDir:      getEnv("PANEL_WEB_DIR", "/app/web"),
	}
	cfg.GeoIPCountryDB = getEnv("GEOIP_COUNTRY_DB", "")

	return cfg
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
