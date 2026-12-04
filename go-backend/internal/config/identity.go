package config

import "os"

// IdentityEnv reads a single ELYRA_* environment variable.
func IdentityEnv(name string) string {
	return os.Getenv(name)
}
