package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Config — настройки приложения.
type Config struct {
	TargetLang    string `json:"target_lang"`
	Provider      string `json:"provider"` // google | yandex | deepl | libre
	DeepLKey      string `json:"deepl_key"`
	YandexKey     string `json:"yandex_key"`
	LibreURL      string `json:"libre_url"`
	LibreKey      string `json:"libre_key"`
	AutoTranslate bool   `json:"auto_translate"`
	AutoUpdate    bool   `json:"auto_update"`
}

func DefaultConfig() *Config {
	return &Config{
		TargetLang:    "ru",
		Provider:      "auto",
		LibreURL:      "https://libretranslate.com",
		AutoTranslate: true,
		AutoUpdate:    true,
	}
}

func configPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".translator")
	} else {
		dir = filepath.Join(dir, "NanoLingo")
	}
	return filepath.Join(dir, "config.json")
}

// legacyConfigPath — путь настроек до переименования в NanoLingo.
func legacyConfigPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".translator")
	} else {
		dir = filepath.Join(dir, "Translator")
	}
	return filepath.Join(dir, "config.json")
}

func LoadConfig() *Config {
	cfg := DefaultConfig()
	data, err := os.ReadFile(configPath())
	if err != nil {
		// Переносим настройки из старой папки Translator, если они есть
		data, err = os.ReadFile(legacyConfigPath())
		if err != nil {
			return cfg
		}
	}
	_ = json.Unmarshal(data, cfg)
	if cfg.TargetLang == "" {
		cfg.TargetLang = "ru"
	}
	if cfg.Provider == "" {
		cfg.Provider = "auto"
	}
	if cfg.LibreURL == "" {
		cfg.LibreURL = "https://libretranslate.com"
	}
	return cfg
}

func SaveConfig(cfg *Config) error {
	p := configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o644)
}
