package config

// SmartOpsConfig is read at startup. The dedicated DSN is never part of the management config.
type SmartOpsConfig struct {
	Enabled   bool `yaml:"enabled" json:"enabled"`
	Scheduler struct {
		Enabled    bool   `yaml:"enabled" json:"enabled"`
		Workers    int    `yaml:"workers" json:"workers"`
		PerAccount int    `yaml:"max-parallel-per-account" json:"max-parallel-per-account"`
		Timezone   string `yaml:"timezone" json:"timezone"`
		DailyCalls int    `yaml:"daily-call-limit" json:"daily-call-limit"`
	} `yaml:"scheduler" json:"scheduler"`
	Intelligence struct {
		Enabled bool `yaml:"enabled" json:"enabled"`
		Samples int  `yaml:"max-samples" json:"max-samples"`
		Days    int  `yaml:"history-retention-days" json:"history-retention-days"`
		Results int  `yaml:"max-results-per-account" json:"max-results-per-account"`
	} `yaml:"intelligence" json:"intelligence"`
	Showcase struct {
		Enabled bool `yaml:"enabled" json:"enabled"`
		API     bool `yaml:"api-enabled" json:"api-enabled"`
		Items   int  `yaml:"max-items-per-group" json:"max-items-per-group"`
		Days    int  `yaml:"retention-days" json:"retention-days"`
	} `yaml:"showcase" json:"showcase"`
}
