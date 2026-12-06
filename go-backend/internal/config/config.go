package config

import (
	"os"
	"path/filepath"
)

type Config struct {
	Addr string
	// DeployDir is the panel install directory (PFG-style layout);
	// used to auto-discover tls/cert.pem + tls/private.key.
	DeployDir string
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
		Addr:        getEnv("SERVER_ADDR", ""),
		DeployDir:   getEnv("PANEL_DEPLOY_DIR", "/opt/Elyra-Panel"),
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

	// PFG 式证书自动发现:部署目录下放好 tls/cert.pem + tls/private.key,
	// 未显式配置证书路径时自动启用;端口未显式指定时默认 443。
	if cfg.CertFile == "" || cfg.KeyFile == "" {
		cert := filepath.Join(cfg.DeployDir, "tls", "cert.pem")
		key := filepath.Join(cfg.DeployDir, "tls", "private.key")
		if fileExists(cert) && fileExists(key) {
			cfg.CertFile = cert
			cfg.KeyFile = key
		}
	}
	if cfg.CertFile != "" && cfg.KeyFile != "" && os.Getenv("SERVER_ADDR") == "" {
		cfg.Addr = ":443"
	}
	if cfg.Addr == "" {
		cfg.Addr = ":6365"
	}

	return cfg
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
