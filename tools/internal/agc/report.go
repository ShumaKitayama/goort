package agc

import "time"

// PhaseTimings records duration breakdown across the 8 AGC execution phases in milliseconds.
type PhaseTimings struct {
	BuildContextResolveMs float64 `json:"build_context_resolve_ms"`
	InputDiscoveryMs      float64 `json:"input_discovery_ms"`
	CacheLookupMs         float64 `json:"cache_lookup_ms"`
	LoadParseTypecheckMs  float64 `json:"load_parse_typecheck_ms"`
	ExtractSummaryMs      float64 `json:"extract_summary_ms"`
	RuleEvalMs            float64 `json:"rule_eval_ms"`
	GraphAggregateMs      float64 `json:"graph_aggregate_ms"`
	CacheWriteMs          float64 `json:"cache_write_ms"`
	TotalMs               float64 `json:"total_ms"`
}

// ExecutionReport captures loader selection, cache behavior, invalidations, and phase timings.
type ExecutionReport struct {
	LoaderName           string            `json:"loader_name"`
	CacheMode            string            `json:"cache_mode"`
	FastPathHit          bool              `json:"fast_path_hit"`
	PackagesTotal        int               `json:"packages_total"`
	PackagesReused       int               `json:"packages_reused"`
	CacheHits            int               `json:"cache_hits"`
	CacheMisses          int               `json:"cache_misses"`
	ReanalyzedPackages   []string          `json:"reanalyzed_packages,omitempty"`
	InvalidationReasons  map[string]string `json:"invalidation_reasons,omitempty"`
	CacheBytes           int64             `json:"cache_bytes"`
	CacheWriteSuppressed bool              `json:"cache_write_suppressed,omitzero"`
	CacheWarning         string            `json:"cache_warning,omitempty"`
	Retries              int               `json:"retries"`
	Phases               PhaseTimings      `json:"phases"`
}

func msSince(start time.Time) float64 {
	return float64(time.Since(start).Nanoseconds()) / 1e6
}
