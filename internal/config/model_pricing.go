package config

// ModelPriceConfig defines USD pricing per 1,000,000 tokens for a model or prefix.
type ModelPriceConfig struct {
	InputPerMillion         float64 `yaml:"input" json:"input"`
	OutputPerMillion        float64 `yaml:"output" json:"output"`
	CacheReadPerMillion     float64 `yaml:"cache-read" json:"cache-read"`
	CacheCreationPerMillion float64 `yaml:"cache-creation" json:"cache-creation"`
	CacheWrite1hPerMillion  float64 `yaml:"cache-creation-1h,omitempty" json:"cache-creation-1h,omitempty"`
	LongThreshold           int64   `yaml:"long-context-threshold,omitempty" json:"long-context-threshold,omitempty"`
	LongInputMultiplier     float64 `yaml:"long-context-input-multiplier,omitempty" json:"long-context-input-multiplier,omitempty"`
	LongOutputMultiplier    float64 `yaml:"long-context-output-multiplier,omitempty" json:"long-context-output-multiplier,omitempty"`
}
