package model

import "time"

type SourceIdentity struct {
	SourceInstanceID string `json:"source_instance_id"`
	SourceNamespace  string `json:"source_namespace"`
	SourceRepository string `json:"source_repository"`
	ChartName        string `json:"chart_name"`
	ChartVersion     string `json:"chart_version"`
}

func (s SourceIdentity) Key() string {
	return s.SourceInstanceID + "|" + s.SourceNamespace + "|" + s.SourceRepository + "|" + s.ChartName + "|" + s.ChartVersion
}

type Whitelist struct {
	SchemaVersion int              `json:"schema_version"`
	Environment   string           `json:"environment"`
	UpdatedAt     string           `json:"updated_at"`
	Entries       []WhitelistEntry `json:"entries"`
}

type WhitelistEntry struct {
	SourceIdentity
	Source                          string `json:"source"`
	ReleasedAt                      string `json:"released_at,omitempty"`
	Commit                          string `json:"commit,omitempty"`
	Operator                        string `json:"operator,omitempty"`
	TicketURL                       string `json:"ticket_url,omitempty"`
	Reason                          string `json:"reason,omitempty"`
	RegisteredWithoutSourcePresence bool   `json:"registered_without_source_presence"`
}

type ChartVersion struct {
	SourceIdentity
	PushedAt  *time.Time
	CreatedAt *time.Time
}

type CleanupPlan struct {
	SchemaVersion      int                `json:"schema_version"`
	PlanID             string             `json:"plan_id"`
	Environment        string             `json:"environment"`
	CreatedAt          string             `json:"created_at"`
	ExpiresAt          string             `json:"expires_at"`
	SourceInstanceID   string             `json:"source_instance_id"`
	SourceName         string             `json:"source_name,omitempty"`
	SourceRepositories []SourceRepository `json:"source_repositories"`
	CleanupTarget      string             `json:"cleanup_target"`
	TargetDeletion     string             `json:"target_deletion"`
	ImageCleanup       string             `json:"image_cleanup"`
	Summary            PlanSummary        `json:"summary"`
	Actions            []PlanAction       `json:"actions"`
}

type SourceRepository struct {
	SourceNamespace  string `json:"source_namespace"`
	SourceRepository string `json:"source_repository"`
}

type PlanSummary struct {
	TotalChartVersions          int                    `json:"total_chart_versions"`
	DeleteChartVersions         int                    `json:"delete_chart_versions"`
	DeleteLimitsByRepository    []RepositoryLimitCheck `json:"delete_limits_by_repository"`
	DeleteLimitsByChart         []ChartLimitCheck      `json:"delete_limits_by_chart"`
	ProtectedByWhitelist        int                    `json:"protected_by_whitelist"`
	ProtectedByRecentDays       int                    `json:"protected_by_recent_days"`
	ProtectedByLatestPerChart   int                    `json:"protected_by_latest_per_chart"`
	ProtectedByMissingTimestamp int                    `json:"protected_by_missing_timestamp"`
}

type RepositoryLimitCheck struct {
	SourceNamespace      string `json:"source_namespace"`
	SourceRepository     string `json:"source_repository"`
	ScannedChartVersions int    `json:"scanned_chart_versions"`
	DeleteChartVersions  int    `json:"delete_chart_versions"`
	MaxCount             int    `json:"max_count"`
	MaxPercent           int    `json:"max_percent"`
	Passed               bool   `json:"passed"`
}

type ChartLimitCheck struct {
	SourceNamespace      string `json:"source_namespace"`
	SourceRepository     string `json:"source_repository"`
	ChartName            string `json:"chart_name"`
	ScannedChartVersions int    `json:"scanned_chart_versions"`
	DeleteChartVersions  int    `json:"delete_chart_versions"`
	MaxCount             int    `json:"max_count"`
	MaxPercent           int    `json:"max_percent"`
	Passed               bool   `json:"passed"`
}

type PlanAction struct {
	Action string `json:"action"`
	SourceIdentity
	EffectiveTimestamp       string `json:"effective_timestamp"`
	EffectiveTimestampSource string `json:"effective_timestamp_source"`
	Reason                   string `json:"reason"`
	ImageCleanup             string `json:"image_cleanup"`
}

type ApplyResult struct {
	SchemaVersion int          `json:"schema_version"`
	Environment   string       `json:"environment"`
	PlanID        string       `json:"plan_id"`
	Deleted       []ApplyEntry `json:"deleted"`
	Skipped       []ApplyEntry `json:"skipped"`
	Failed        []ApplyEntry `json:"failed"`
}

type ApplyEntry struct {
	SourceIdentity
	Status  string  `json:"status"`
	AuditID *string `json:"audit_id"`
	Message string  `json:"message,omitempty"`
}
