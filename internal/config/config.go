package config

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

type Config struct {
	SchemaVersion      int                `yaml:"config_schema_version"`
	Environment        string             `yaml:"environment"`
	Registry           Registry           `yaml:"registry"`
	SourceRepositories []SourceRepository `yaml:"source_repositories"`
	WhitelistStore     WhitelistStore     `yaml:"whitelist_store"`
	Retention          Retention          `yaml:"retention"`
	Safety             Safety             `yaml:"safety"`
	Plan               Plan               `yaml:"plan"`
	Cleanup            Cleanup            `yaml:"cleanup"`
}

type Registry struct {
	SourceName       string      `yaml:"source_name"`
	SourceInstanceID string      `yaml:"source_instance_id"`
	Type             string      `yaml:"type"`
	Credentials      Credentials `yaml:"credentials"`
}

type Credentials struct {
	SecretIDEnv  string `yaml:"secret_id_env"`
	SecretKeyEnv string `yaml:"secret_key_env"`
	TokenEnv     string `yaml:"token_env"`
}

type SourceRepository struct {
	SourceNamespace  string `yaml:"source_namespace"`
	SourceRepository string `yaml:"source_repository"`
}

type WhitelistStore struct {
	Type                string      `yaml:"type"`
	Repository          string      `yaml:"repository"`
	Credentials         Credentials `yaml:"credentials"`
	LatestKey           string      `yaml:"latest_key"`
	HistoryPrefix       string      `yaml:"history_prefix"`
	OnFetchFailed       string      `yaml:"on_fetch_failed"`
	OnInvalidJSON       string      `yaml:"on_invalid_json"`
	OnUnsupportedSchema string      `yaml:"on_unsupported_schema"`
}

type Retention struct {
	RecentDays         int    `yaml:"recent_days"`
	MinLatestPerChart  int    `yaml:"min_latest_per_chart"`
	TimeBasis          string `yaml:"time_basis"`
	LatestSortBy       string `yaml:"latest_sort_by"`
	OnMissingTimestamp string `yaml:"on_missing_timestamp"`
}

type Safety struct {
	MaxDeletePerRepository DeleteLimit `yaml:"max_delete_per_repository"`
	MaxDeletePerChart      DeleteLimit `yaml:"max_delete_per_chart"`
}

type DeleteLimit struct {
	MaxCount   int    `yaml:"max_count"`
	MaxPercent int    `yaml:"max_percent"`
	OnExceeded string `yaml:"on_exceeded"`
}

type Plan struct {
	ExpiresAfterHours                 int  `yaml:"expires_after_hours"`
	ApplyRevalidatesWhitelist         bool `yaml:"apply_revalidates_whitelist"`
	ApplyRevalidatesSourceChartExists bool `yaml:"apply_revalidates_source_chart_exists"`
}

type Cleanup struct {
	DeleteImages bool `yaml:"delete_images"`
}

func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, err
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) Validate() error {
	if c.SchemaVersion != 1 {
		return fmt.Errorf("config_schema_version must be 1")
	}
	if c.Environment == "" {
		return fmt.Errorf("environment is required")
	}
	if c.Registry.SourceInstanceID == "" {
		return fmt.Errorf("registry.source_instance_id is required")
	}
	if c.Environment != c.Registry.SourceInstanceID {
		return fmt.Errorf("environment must equal registry.source_instance_id")
	}
	segment := "whitelist/" + c.Environment + "/"
	if !strings.HasPrefix(c.WhitelistStore.LatestKey, segment) || !strings.HasPrefix(c.WhitelistStore.HistoryPrefix, segment) {
		return fmt.Errorf("whitelist path must include environment segment %q", segment)
	}
	if len(c.SourceRepositories) == 0 {
		return fmt.Errorf("source_repositories must contain at least one repository")
	}
	seen := map[string]bool{}
	for _, repo := range c.SourceRepositories {
		if repo.SourceNamespace == "" || repo.SourceRepository == "" {
			return fmt.Errorf("source repository namespace and repository are required")
		}
		key := repo.SourceNamespace + "/" + repo.SourceRepository
		if seen[key] {
			return fmt.Errorf("duplicate source repository %s", key)
		}
		seen[key] = true
	}
	if !c.Plan.ApplyRevalidatesWhitelist {
		return fmt.Errorf("plan.apply_revalidates_whitelist must be true")
	}
	if !c.Plan.ApplyRevalidatesSourceChartExists {
		return fmt.Errorf("plan.apply_revalidates_source_chart_exists must be true")
	}
	return nil
}

func (c Config) AllowsRepository(namespace, repository string) bool {
	for _, repo := range c.SourceRepositories {
		if repo.SourceNamespace == namespace && repo.SourceRepository == repository {
			return true
		}
	}
	return false
}
