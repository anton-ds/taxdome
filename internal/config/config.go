// Package config reads the service configuration from the environment.
package config

import (
	"fmt"
	"os"
)

// Config holds everything the process needs to start.
type Config struct {
	Addr       string
	DBHost     string
	DBPort     string
	DBUser     string
	DBPassword string
	DBName     string
}

// FromEnv reads the configuration once; main calls it and passes the result on.
func FromEnv(getenv func(string) string) (Config, error) {
	c := Config{
		Addr:       orDefault(getenv("APP_ADDR"), ":8080"),
		DBHost:     orDefault(getenv("DB_HOST"), "localhost"),
		DBPort:     orDefault(getenv("DB_PORT"), "5432"),
		DBUser:     getenv("DB_USER"),
		DBPassword: getenv("DB_PASSWORD"),
		DBName:     getenv("DB_NAME"),
	}
	for name, v := range map[string]string{"DB_USER": c.DBUser, "DB_PASSWORD": c.DBPassword, "DB_NAME": c.DBName} {
		if v == "" {
			return Config{}, fmt.Errorf("config: %s is required", name)
		}
	}
	return c, nil
}

// OSEnv is the production getenv.
func OSEnv(k string) string { return os.Getenv(k) }

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
