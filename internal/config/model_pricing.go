package config

// ModelPriceConfig defines USD pricing per 1,000,000 tokens for a model or prefix.
type ModelPriceConfig struct {
	InputPerMillion         float64 `yaml:"input" json:"input"`
	OutputPerMillion        float64 `yaml:"output" json:"output"`
	CacheReadPerMillion     float64 `yaml:"cache-read" json:"cache-read"`
	CacheCreationPerMillion float64 `yaml:"cache-creation" json:"cache-creation"`
}
