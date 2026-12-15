package aihub

// AuthConfig mirrors ~/.config/aihub/auth.json shared with aihub-ctl.
type AuthConfig struct {
	BaseURL      string `json:"base_url"`
	RelayURL     string `json:"relay_url"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresAtMs  int64  `json:"expires_at_ms"`
	MainKeyID    int    `json:"main_key_id"`
	TestKeyID    int    `json:"test_key_id"`
}

type KeyInfo struct {
	ID               int     `json:"id"`
	Name             string  `json:"name"`
	MaskedKey        string  `json:"maskedKey"`
	GroupID          int     `json:"groupId"`
	GroupCode        string  `json:"groupCode"`
	RateMultiplier   float64 `json:"rateMultiplier"`
	FailoverEnabled  bool    `json:"failoverEnabled"`
	FailoverGroupIDs []int   `json:"failoverGroupIds"`
	Role             string  `json:"role"` // "MAIN", "TEST", ""
}

type UsageSummary struct {
	KeyID          int     `json:"keyId"`
	RequestCount   int     `json:"requestCount"`
	TotalInput     int64   `json:"totalInput"`
	CachedInput    int64   `json:"cachedInput"`
	TotalOutput    int64   `json:"totalOutput"`
	CacheHitPct    float64 `json:"cacheHitPct"`
	ActualCostUSD  float64 `json:"actualCostUsd"`
	TTFTP50Ms      int     `json:"ttftP50Ms"`
	TTFTP90Ms      int     `json:"ttftP90Ms"`
}

type DashboardStatus struct {
	Connected       bool         `json:"connected"`
	Error           string       `json:"error,omitempty"`
	BalanceUSD      float64      `json:"balanceUsd"`
	Concurrency     int          `json:"concurrency"`
	ExpiresAt       string       `json:"expiresAt"`
	ExpiresInSec    int64        `json:"expiresInSec"`
	MainKey         *KeyInfo     `json:"mainKey,omitempty"`
	TestKey         *KeyInfo     `json:"testKey,omitempty"`
	MainKeyID       int          `json:"mainKeyId"`
	TestKeyID       int          `json:"testKeyId"`
	Usage           UsageSummary `json:"usage"`
	HallProbeBlank  bool         `json:"hallProbeBlank"`
}

type ProviderItem struct {
	GID        int     `json:"gid"`
	Code       string  `json:"code"`
	Tag        string  `json:"tag"` // "GOOD", "NEW", "BAD"
	Rate       float64 `json:"rate"`
	SR1h       float64 `json:"sr1h"`
	PSR6       float64 `json:"psr6"`       // -1 when blank
	HasPSR6    bool    `json:"hasPsr6"`
	TTFTMs     float64 `json:"ttftMs"`
	TPS        float64 `json:"tps"`
	CacheStr   string  `json:"cacheStr"`
	CachePct   float64 `json:"cachePct"`
	Stars      float64 `json:"stars"`
	Votes      int     `json:"votes"`
	PopPct     float64 `json:"popPct"`
	Detail     string  `json:"detail"`
	Available  bool    `json:"available"`
}

type HallListResponse struct {
	Items          []ProviderItem `json:"items"`
	TotalMatched   int            `json:"totalMatched"`
	HallProbeBlank bool           `json:"hallProbeBlank"`
	FetchedAt      string         `json:"fetchedAt"`
}

type ProbeCallDetail struct {
	Tag    string `json:"tag"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Ms     int    `json:"ms"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	Text   string `json:"text,omitempty"`
	InTok  int    `json:"inTok"`
	OK     bool   `json:"ok"`
	Err    string `json:"err,omitempty"`
}

type ProbeResult struct {
	GID            int               `json:"gid"`
	Code           string            `json:"code"`
	Rate           float64           `json:"rate"`
	Verdict        string            `json:"verdict"`
	Passed         bool              `json:"passed"`
	ZeroInjection  bool              `json:"zeroInjection"`
	AudioOK        int               `json:"audioOk"`
	AudioTotal     int               `json:"audioTotal"`
	DisabledOK     int               `json:"disabledOk"`
	DisabledTotal  int               `json:"disabledTotal"`
	BogusStatus    string            `json:"bogusStatus"`
	BogusEffort    string            `json:"bogusEffort"`
	InTokText      int               `json:"inTokText"`
	InTokAudio     int               `json:"inTokAudio"`
	AvgMs          int               `json:"avgMs"`
	CacheStr       string            `json:"cacheStr"`
	CachePct       float64           `json:"cachePct"`
	SR1h           float64           `json:"sr1h"`
	PSR6           float64           `json:"psr6"`
	HasPSR6        bool              `json:"hasPsr6"`
	Stars          float64           `json:"stars"`
	Votes          int               `json:"votes"`
	PopPct         float64           `json:"popPct"`
	Detail         string            `json:"detail"`
	// Recommendation positioning
	PositionTag    string            `json:"positionTag"`
	PositionTier   string            `json:"positionTier"` // ultra-bargain, clean-fast, client-stable, fast-bargain, clean-balanced, oauth-long, fail
	PositionReason string            `json:"positionReason"`
	BestFor        string            `json:"bestFor"`
	Score          float64           `json:"score"`
	Calls          []ProbeCallDetail `json:"calls"`
	ProbedAt       string            `json:"probedAt"`
}

type HuntOptions struct {
	Mode          string  `json:"mode"` // "bargain", "stable", "clean"
	MaxRate       float64 `json:"maxRate"`
	TopN          int     `json:"topN"`
	IncludeBad    bool    `json:"includeBad"`
	AutoSwitch    bool    `json:"autoSwitch"`
	TimeoutSec    int     `json:"timeoutSec"`
	CustomGIDs    []int   `json:"customGids,omitempty"`
}

type HuntProgressEvent struct {
	RunID      string       `json:"runId"`
	Phase      string       `json:"phase"` // "fetching", "probing", "result", "switching", "done", "error"
	Current    int          `json:"current"`
	Total      int          `json:"total"`
	Message    string       `json:"message"`
	Latest     *ProbeResult `json:"latest,omitempty"`
	SwitchedTo *KeyInfo     `json:"switchedTo,omitempty"`
}

type HuntSummary struct {
	RunID           string        `json:"runId"`
	Mode            string        `json:"mode"`
	HallProbeBlank  bool          `json:"hallProbeBlank"`
	StartedAt       string        `json:"startedAt"`
	FinishedAt      string        `json:"finishedAt"`
	TotalProbed     int           `json:"totalProbed"`
	PassedCount     int           `json:"passedCount"`
	Results         []ProbeResult `json:"results"`
	Recommended     *ProbeResult  `json:"recommended,omitempty"`
	RecommendReason string        `json:"recommendReason"`
	AutoSwitched    bool          `json:"autoSwitched"`
	SwitchedKey     *KeyInfo      `json:"switchedKey,omitempty"`
}

type SettingsPayload struct {
	RefreshToken string `json:"refreshToken"`
	MainKeyID    int    `json:"mainKeyId"`
	TestKeyID    int    `json:"testKeyId"`
}
