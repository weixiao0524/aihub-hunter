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
	// NeedLogin is true when there is no usable sign-in (never signed in, or the
	// stored login was rejected) so the UI should offer "sign in".
	NeedLogin bool `json:"needLogin"`
	// NeedKeys is true when signed in but the main/test key has not been chosen
	// (or no longer exists), so the UI should offer "choose keys".
	NeedKeys bool `json:"needKeys"`
}

// LoginResult is the outcome of the sign-in window. SignedIn is true only when a new login was
// taken over; closing or cancelling the window leaves it false with the unchanged status.
type LoginResult struct {
	SignedIn bool            `json:"signedIn"`
	Status   DashboardStatus `json:"status"`
}

// KeyChoice is an API key shown in the key picker, in plain terms: a name, a masked
// secret, the group it is bound to and whether it looks like it is in daily use.
type KeyChoice struct {
	ID             int     `json:"id"`
	Name           string  `json:"name"`
	MaskedKey      string  `json:"maskedKey"`
	GroupID        int     `json:"groupId"`
	GroupCode      string  `json:"groupCode"`
	RateMultiplier float64 `json:"rateMultiplier"`
	// UsageCount is how many of the key's most recent usage records exist (0 = never used,
	// -1 = could not be read).
	UsageCount int `json:"usageCount"`
	// LooksLikeTest is true when the key's name suggests it is meant for testing.
	LooksLikeTest bool `json:"looksLikeTest"`
}

// KeySetup is the key picker's content: every key plus a suggested main/test pair.
type KeySetup struct {
	Keys []KeyChoice `json:"keys"`
	// MainKeyID and TestKeyID are pre-selected suggestions (0 = no suggestion).
	MainKeyID int `json:"mainKeyId"`
	TestKeyID int `json:"testKeyId"`
	// Confident is true when both keys were chosen for a clear reason.
	Confident bool `json:"confident"`
	// NeedMoreKeys is true when the account has fewer than two keys, so a dedicated
	// test key cannot be chosen without creating one on the website first.
	NeedMoreKeys bool   `json:"needMoreKeys"`
	Message      string `json:"message"`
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

// SettingsPayload carries the advanced manual settings. Key IDs are optional (0 keeps the
// stored value); normal users pick keys by name with SelectKeys instead.
type SettingsPayload struct {
	RefreshToken string `json:"refreshToken"`
	MainKeyID    int    `json:"mainKeyId"`
	TestKeyID    int    `json:"testKeyId"`
}
