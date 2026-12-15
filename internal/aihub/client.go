package aihub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultBaseURL  = "https://aihub.top"
	DefaultRelayURL = "https://aihub.dog"
)

// dialTimeout bounds connecting to one address; failing over to the other one takes over after it.
const dialTimeout = 5 * time.Second

var KnownGood = map[int]bool{
	982: true, 506: true, 207: true, 501: true, 201: true,
	859: true, 860: true, 1031: true, 1108: true, 1110: true,
	852: true, 579: true, 190: true, 1129: true, 794: true,
	843: true, 908: true,
}

var KnownBad = map[int]bool{
	628: true, 280: true, 480: true, 991: true, 314: true, 189: true, 1018: true,
	1103: true, 140: true, 177: true, 1032: true, 270: true, 195: true, 197: true,
	896: true, 639: true, 145: true, 636: true, 771: true, 655: true, 429: true,
	496: true, 959: true, 1084: true, 842: true, 1027: true, 439: true, 580: true,
	909: true, 906: true, 382: true, 461: true, 166: true, 263: true, 395: true,
	330: true, 409: true, 178: true, 931: true, 324: true, 1086: true, 938: true,
	379: true, 681: true, 768: true, 1024: true, 685: true,
}

// ErrNeedLogin marks every failure that only signing in again can fix: no stored login,
// or a login the server rejected. The UI offers "sign in" for it.
var ErrNeedLogin = errors.New("还没有登录，或登录已过期")

// ErrNeedKeys marks a missing key choice: signed in, but the main or test key is not set.
var ErrNeedKeys = errors.New("还没有选择要使用的 Key")

type Client struct {
	configDir  string
	authPath   string
	lockPath   string
	httpClient *http.Client
	mu         sync.Mutex
	wavB64     string

	baseMu        sync.Mutex
	preferredBase string // the website address that answered last; tried first next time
}

func NewClient(wavB64 string) *Client {
	home, _ := os.UserHomeDir()
	cfgDir := filepath.Join(home, ".config", "aihub")
	tr := &http.Transport{
		// Some networks black-hole one of the two addresses; give up on it quickly and fail over.
		DialContext:         (&net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        20,
		IdleConnTimeout:     30 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	return &Client{
		configDir: cfgDir,
		authPath:  filepath.Join(cfgDir, "auth.json"),
		lockPath:  filepath.Join(cfgDir, "auth.lock"),
		httpClient: &http.Client{
			Transport: tr,
			Timeout:   30 * time.Second,
		},
		wavB64: wavB64,
	}
}

func MaskKey(k string) string {
	if len(k) < 12 {
		return "***"
	}
	return k[:7] + "..." + k[len(k)-4:]
}

func (c *Client) LoadAuth() (AuthConfig, error) {
	b, err := os.ReadFile(c.authPath)
	if err != nil {
		return AuthConfig{}, ErrNeedLogin
	}
	var cfg AuthConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return AuthConfig{}, fmt.Errorf("凭证文件解析失败: %w", err)
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if cfg.RelayURL == "" {
		cfg.RelayURL = DefaultRelayURL
	}
	return cfg, nil
}

func (c *Client) saveAuthAtomic(cfg AuthConfig) error {
	if err := os.MkdirAll(c.configDir, 0o700); err != nil {
		return err
	}
	_ = os.Chmod(c.configDir, 0o700)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(c.configDir, "auth.*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, c.authPath)
}

func (c *Client) withFileLock(fn func() error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.MkdirAll(c.configDir, 0o700); err != nil {
		return err
	}
	lf, err := os.OpenFile(c.lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lf.Close()
	unlock, err := lockFile(lf)
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

func (c *Client) UpdateSettings(p SettingsPayload) error {
	return c.withFileLock(func() error {
		cfg, err := c.LoadAuth()
		if err != nil {
			cfg = AuthConfig{BaseURL: DefaultBaseURL, RelayURL: DefaultRelayURL}
		}
		if rt := strings.TrimSpace(p.RefreshToken); rt != "" {
			cfg.RefreshToken = rt
			cfg.AccessToken = ""
			cfg.ExpiresAtMs = 0
		}
		if p.MainKeyID > 0 {
			cfg.MainKeyID = p.MainKeyID
		}
		if p.TestKeyID > 0 {
			cfg.TestKeyID = p.TestKeyID
		}
		return c.saveAuthAtomic(cfg)
	})
}

func (c *Client) doRawJSON(ctx context.Context, method, fullURL, token string, body any) (int, []byte, error) {
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
	}
	attempts := 1
	if method == http.MethodGet || method == http.MethodPut || method == http.MethodDelete {
		attempts = 3
	}
	var lastErr error
	for i := 0; i < attempts; i++ {
		var rdr io.Reader
		if bodyBytes != nil {
			rdr = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(ctx, method, fullURL, rdr)
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("User-Agent", "aihub-hunter/1.0")
		req.Header.Set("Accept", "application/json")
		if bodyBytes != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = err
			if i+1 < attempts && !isDialError(err) {
				time.Sleep(time.Duration(400*(i+1)) * time.Millisecond)
				continue
			}
			return 0, nil, lastErr
		}
		raw, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			if i+1 < attempts {
				time.Sleep(time.Duration(400*(i+1)) * time.Millisecond)
				continue
			}
			return resp.StatusCode, nil, lastErr
		}
		return resp.StatusCode, raw, nil
	}
	return 0, nil, lastErr
}

func (c *Client) RefreshLocked(ctx context.Context, force bool) (AuthConfig, error) {
	var result AuthConfig
	err := c.withFileLock(func() error {
		cfg, err := c.LoadAuth()
		if err != nil {
			return err
		}
		nowMs := time.Now().UnixMilli()
		if !force && cfg.AccessToken != "" && cfg.ExpiresAtMs > nowMs+120_000 {
			result = cfg
			return nil
		}
		if cfg.RefreshToken == "" {
			return ErrNeedLogin
		}
		if err := c.exchangeRefresh(ctx, &cfg); err != nil {
			return err
		}
		if err := c.saveAuthAtomic(cfg); err != nil {
			return err
		}
		result = cfg
		return nil
	})
	return result, err
}

// exchangeRefresh trades cfg.RefreshToken for a fresh token pair and writes it into cfg.
// It never saves: callers decide whether the result is worth keeping.
func (c *Client) exchangeRefresh(ctx context.Context, cfg *AuthConfig) error {
	var lastErr error
	bases := uniqueBases(cfg.BaseURL, cfg.RelayURL)
	var failed []string // addresses that did not answer, with why
	for _, base := range c.orderBases(bases) {
		st, raw, err := c.doRawJSON(ctx, http.MethodPost, base+"/api/v1/auth/refresh", "", map[string]string{
			"refresh_token": cfg.RefreshToken,
		})
		if err != nil {
			lastErr = err
			failed = append(failed, base)
			continue
		}
		c.rememberBase(base)
		var parsed struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Data    *struct {
				AccessToken  string `json:"access_token"`
				RefreshToken string `json:"refresh_token"`
				ExpiresIn    int64  `json:"expires_in"`
			} `json:"data"`
		}
		_ = json.Unmarshal(raw, &parsed)
		if st != 200 || parsed.Code != 0 || parsed.Data == nil || parsed.Data.AccessToken == "" {
			return refreshRejected(st, parsed.Message)
		}
		cfg.AccessToken = parsed.Data.AccessToken
		if parsed.Data.RefreshToken != "" {
			cfg.RefreshToken = parsed.Data.RefreshToken
		}
		expSec := parsed.Data.ExpiresIn
		if expSec <= 0 {
			expSec = 3600
		}
		cfg.ExpiresAtMs = time.Now().UnixMilli() + expSec*1000
		return nil
	}
	if len(bases) > 1 && len(failed) == len(bases) {
		// The mirror answers ordinary requests but does not serve the sign-in endpoints, so when the
		// main address is unreachable from this network, refreshing the login cannot work at all.
		return fmt.Errorf("连不上 %s（当前网络可能屏蔽了它）。刷新登录只能访问它，备用地址不支持这一步，请开启代理或 VPN 后重试。详细：%w", bases[0], lastErr)
	}
	return fmt.Errorf("连接 AIHub 失败，请检查网络后重试: %w", lastErr)
}

// refreshRejected turns the server's refusal into an error. A 4xx answer means the stored
// login is no good (sign in again); anything else (5xx, rate limit, timeout) is transient.
func refreshRejected(status int, message string) error {
	if status >= 400 && status < 500 && status != 408 && status != 429 {
		return fmt.Errorf("%w（服务器返回 HTTP %d：%s）", ErrNeedLogin, status, message)
	}
	return fmt.Errorf("AIHub 暂时无法刷新登录 (HTTP %d): %s", status, message)
}

// AdoptRefreshToken checks a refresh token the user (or the login window) produced and, only
// if the server accepts it, makes it the stored login. A rejected token leaves the working
// login untouched, so a bad paste can never lock the user out.
func (c *Client) AdoptRefreshToken(ctx context.Context, token string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return errors.New("没有拿到登录令牌")
	}
	return c.withFileLock(func() error {
		cfg, err := c.LoadAuth()
		if err != nil {
			cfg = AuthConfig{BaseURL: DefaultBaseURL, RelayURL: DefaultRelayURL}
		}
		candidate := cfg
		candidate.RefreshToken = token
		candidate.AccessToken = ""
		candidate.ExpiresAtMs = 0
		if err := c.exchangeRefresh(ctx, &candidate); err != nil {
			return err
		}
		return c.saveAuthAtomic(candidate)
	})
}

// SiteURL is the website address users sign in at.
func (c *Client) SiteURL() string {
	cfg, err := c.LoadAuth()
	if err != nil || cfg.BaseURL == "" {
		return DefaultBaseURL
	}
	return strings.TrimRight(cfg.BaseURL, "/")
}

// SiteOrigins lists the website origins whose pages may hold the sign-in.
func (c *Client) SiteOrigins() []string {
	cfg, err := c.LoadAuth()
	if err != nil {
		cfg = AuthConfig{BaseURL: DefaultBaseURL, RelayURL: DefaultRelayURL}
	}
	return uniqueBases(cfg.BaseURL, cfg.RelayURL)
}

// orderBases puts the address that answered last first, so one that is unreachable from this
// network costs a wait once, not on every request.
func (c *Client) orderBases(bases []string) []string {
	c.baseMu.Lock()
	p := c.preferredBase
	c.baseMu.Unlock()
	if p == "" || len(bases) < 2 || bases[0] == p {
		return bases
	}
	for i, b := range bases {
		if b == p {
			out := append([]string{b}, bases[:i]...)
			return append(out, bases[i+1:]...)
		}
	}
	return bases
}

func (c *Client) rememberBase(base string) {
	c.baseMu.Lock()
	c.preferredBase = base
	c.baseMu.Unlock()
}

// isDialError reports a failure to even connect (refused, unreachable, timed out): trying the
// same address again a moment later does not help, the other address might.
func isDialError(err error) bool {
	var oe *net.OpError
	return errors.As(err, &oe) && oe.Op == "dial"
}

func uniqueBases(a, b string) []string {
	a = strings.TrimRight(a, "/")
	b = strings.TrimRight(b, "/")
	if a == "" {
		a = DefaultBaseURL
	}
	if b == "" || b == a {
		return []string{a}
	}
	return []string{a, b}
}

func (c *Client) apiCall(ctx context.Context, method, path string, body any) (int, []byte, error) {
	cfg, err := c.RefreshLocked(ctx, false)
	if err != nil {
		return 0, nil, err
	}
	bases := c.orderBases(uniqueBases(cfg.BaseURL, cfg.RelayURL))
	callOnce := func(tok string) (int, []byte, error) {
		var lastErr error
		for _, base := range bases {
			st, raw, err := c.doRawJSON(ctx, method, base+path, tok, body)
			if err != nil {
				lastErr = err
				continue
			}
			c.rememberBase(base)
			return st, raw, nil
		}
		return 0, nil, lastErr
	}

	st, raw, err := callOnce(cfg.AccessToken)
	if err != nil {
		return 0, nil, err
	}
	if st == 401 {
		cfg, err = c.RefreshLocked(ctx, true)
		if err != nil {
			return 401, raw, err
		}
		return callOnce(cfg.AccessToken)
	}
	return st, raw, nil
}

type rawAPIKey struct {
	ID               int    `json:"id"`
	Name             string `json:"name"`
	Key              string `json:"key"`
	GroupID          int    `json:"group_id"`
	FailoverEnabled  bool   `json:"failover_enabled"`
	FailoverGroupIDs []int  `json:"failover_group_ids"`
	Group            *struct {
		ID             int     `json:"id"`
		Name           string  `json:"name"`
		PublicCode     string  `json:"public_code"`
		RateMultiplier float64 `json:"rate_multiplier"`
	} `json:"group"`
}

func (c *Client) fetchRawKeys(ctx context.Context) ([]rawAPIKey, error) {
	st, raw, err := c.apiCall(ctx, http.MethodGet, "/api/v1/keys?page=1&page_size=100&status=active&sort_by=created_at&sort_order=desc&timezone=Asia%2FTaipei", nil)
	if err != nil {
		return nil, err
	}
	if st != 200 {
		return nil, fmt.Errorf("获取密钥列表失败 (HTTP %d)", st)
	}
	var resp struct {
		Data struct {
			Items []rawAPIKey `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	return resp.Data.Items, nil
}

func (c *Client) GetTestKeySecret(ctx context.Context) (string, int, error) {
	cfg, err := c.LoadAuth()
	if err != nil {
		return "", 0, err
	}
	if cfg.TestKeyID <= 0 {
		return "", 0, fmt.Errorf("%w：扫描需要一个专用测试 Key，请先在「连接设置」里选择", ErrNeedKeys)
	}
	keys, err := c.fetchRawKeys(ctx)
	if err != nil {
		return "", 0, err
	}
	for _, k := range keys {
		if k.ID == cfg.TestKeyID {
			return k.Key, k.ID, nil
		}
	}
	return "", cfg.TestKeyID, fmt.Errorf("%w：之前选择的测试 Key 已不存在，请重新选择", ErrNeedKeys)
}

func (c *Client) ListKeys(ctx context.Context) ([]KeyInfo, error) {
	cfg, _ := c.LoadAuth()
	rawKeys, err := c.fetchRawKeys(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]KeyInfo, 0, len(rawKeys))
	for _, k := range rawKeys {
		info := rawToKeyInfo(k, cfg.MainKeyID, cfg.TestKeyID)
		out = append(out, info)
	}
	return out, nil
}

func rawToKeyInfo(k rawAPIKey, mainID, testID int) KeyInfo {
	code := ""
	rate := 0.0
	if k.Group != nil {
		code = k.Group.PublicCode
		if code == "" {
			code = k.Group.Name
		}
		rate = k.Group.RateMultiplier
	}
	role := ""
	if k.ID == mainID {
		role = "MAIN"
	} else if k.ID == testID {
		role = "TEST"
	}
	return KeyInfo{
		ID:               k.ID,
		Name:             k.Name,
		MaskedKey:        MaskKey(k.Key),
		GroupID:          k.GroupID,
		GroupCode:        code,
		RateMultiplier:   rate,
		FailoverEnabled:  k.FailoverEnabled,
		FailoverGroupIDs: k.FailoverGroupIDs,
		Role:             role,
	}
}

func (c *Client) SwitchKeyGroup(ctx context.Context, keyID, groupID int) (*KeyInfo, error) {
	cfg, _ := c.LoadAuth()
	if keyID <= 0 {
		keyID = cfg.MainKeyID
	}
	if keyID <= 0 {
		return nil, fmt.Errorf("%w：请先在「连接设置」里选择日常使用的 Key", ErrNeedKeys)
	}
	st, raw, err := c.apiCall(ctx, http.MethodPut, fmt.Sprintf("/api/v1/keys/%d", keyID), map[string]int{
		"group_id": groupID,
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Code    int       `json:"code"`
		Message string    `json:"message"`
		Data    rawAPIKey `json:"data"`
	}
	_ = json.Unmarshal(raw, &resp)
	if st != 200 || resp.Code != 0 {
		return nil, fmt.Errorf("切换分组失败 (HTTP %d): %s", st, resp.Message)
	}
	info := rawToKeyInfo(resp.Data, cfg.MainKeyID, cfg.TestKeyID)
	return &info, nil
}

func (c *Client) GetUsage(ctx context.Context, keyID, limit int) (UsageSummary, error) {
	cfg, _ := c.LoadAuth()
	if keyID <= 0 {
		keyID = cfg.MainKeyID
	}
	if keyID <= 0 {
		return UsageSummary{}, ErrNeedKeys
	}
	if limit <= 0 {
		limit = 30
	}
	path := fmt.Sprintf("/api/v1/usage?page=1&page_size=%d&api_key_id=%d&timezone=Asia%%2FTaipei", limit, keyID)
	st, raw, err := c.apiCall(ctx, http.MethodGet, path, nil)
	if err != nil {
		return UsageSummary{KeyID: keyID}, err
	}
	if st != 200 {
		return UsageSummary{KeyID: keyID}, fmt.Errorf("获取用量失败 (HTTP %d)", st)
	}
	var resp struct {
		Data struct {
			Items []struct {
				InputTokens     int64   `json:"input_tokens"`
				CacheReadTokens int64   `json:"cache_read_tokens"`
				OutputTokens    int64   `json:"output_tokens"`
				ActualCost      float64 `json:"actual_cost"`
				TotalCost       float64 `json:"total_cost"`
				FirstTokenMs    int     `json:"first_token_ms"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return UsageSummary{KeyID: keyID}, err
	}
	sum := UsageSummary{KeyID: keyID, RequestCount: len(resp.Data.Items)}
	ttfts := make([]int, 0, len(resp.Data.Items))
	for _, it := range resp.Data.Items {
		sum.TotalInput += it.InputTokens + it.CacheReadTokens
		sum.CachedInput += it.CacheReadTokens
		sum.TotalOutput += it.OutputTokens
		cost := it.ActualCost
		if cost == 0 {
			cost = it.TotalCost
		}
		sum.ActualCostUSD += cost
		if it.FirstTokenMs > 0 {
			ttfts = append(ttfts, it.FirstTokenMs)
		}
	}
	if sum.TotalInput > 0 {
		sum.CacheHitPct = float64(sum.CachedInput) / float64(sum.TotalInput) * 100.0
	}
	if len(ttfts) > 0 {
		sort.Ints(ttfts)
		sum.TTFTP50Ms = ttfts[len(ttfts)/2]
		p90Idx := int(float64(len(ttfts)) * 0.9)
		if p90Idx >= len(ttfts) {
			p90Idx = len(ttfts) - 1
		}
		sum.TTFTP90Ms = ttfts[p90Idx]
	}
	return sum, nil
}

func (c *Client) GetDashboardStatus(ctx context.Context) DashboardStatus {
	cfg, err := c.RefreshLocked(ctx, false)
	if err != nil {
		stored, _ := c.LoadAuth()
		return DashboardStatus{
			Connected: false, Error: err.Error(), NeedLogin: errors.Is(err, ErrNeedLogin),
			MainKeyID: stored.MainKeyID, TestKeyID: stored.TestKeyID,
		}
	}
	st, raw, err := c.apiCall(ctx, http.MethodGet, "/api/v1/auth/me", nil)
	if err != nil {
		return DashboardStatus{Connected: false, Error: err.Error(), MainKeyID: cfg.MainKeyID, TestKeyID: cfg.TestKeyID}
	}
	if st != 200 {
		return DashboardStatus{Connected: false, Error: fmt.Sprintf("认证检查失败 HTTP %d", st), MainKeyID: cfg.MainKeyID, TestKeyID: cfg.TestKeyID}
	}
	var me struct {
		Data struct {
			Balance     float64 `json:"balance"`
			Concurrency int     `json:"concurrency"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &me)

	expTime := time.UnixMilli(cfg.ExpiresAtMs)
	status := DashboardStatus{
		Connected:    true,
		BalanceUSD:   me.Data.Balance,
		Concurrency:  me.Data.Concurrency,
		ExpiresAt:    expTime.Format("2006-01-02 15:04"),
		ExpiresInSec: int64(time.Until(expTime).Seconds()),
		MainKeyID:    cfg.MainKeyID,
		TestKeyID:    cfg.TestKeyID,
	}

	if keys, err := c.ListKeys(ctx); err == nil {
		for i := range keys {
			k := keys[i]
			if cfg.MainKeyID > 0 && k.ID == cfg.MainKeyID {
				cp := k
				status.MainKey = &cp
			} else if cfg.TestKeyID > 0 && k.ID == cfg.TestKeyID {
				cp := k
				status.TestKey = &cp
			}
		}
		// Only judged when the key list was actually read: a failed read says nothing.
		status.NeedKeys = status.MainKey == nil || status.TestKey == nil
	}
	if status.MainKey != nil {
		if u, err := c.GetUsage(ctx, cfg.MainKeyID, 30); err == nil {
			status.Usage = u
		}
	}
	return status
}

type rawProviderItem struct {
	GroupID                int                `json:"group_id"`
	Code                   string             `json:"code"`
	Platform               string             `json:"platform"`
	Available              bool               `json:"available"`
	VisibleInHall          *bool              `json:"visible_in_hall"`
	ProbeState             string             `json:"probe_state"`
	RateMultiplier         *float64           `json:"rate_multiplier"`
	ProbeSuccessRate6h     *float64           `json:"probe_success_rate_6h"`
	RuntimeTrimmedAvgTTFT  *float64           `json:"runtime_trimmed_avg_ttft_ms"`
	ProbeTTFTMs            *float64           `json:"probe_ttft_ms"`
	SummaryTPS             *float64           `json:"summary_tps"`
	OutputTPS              *float64           `json:"output_tps"`
	CacheHitRate           any                `json:"cache_hit_rate"`
	PublicDetail           string             `json:"public_detail"`
	MultiplierWarnings     []any              `json:"multiplier_warnings"`
	SuccessRates           map[string]float64 `json:"success_rates"`
	CatalogueModels        map[string]int     `json:"catalogue_models"`
	InputComparison        *struct {
		Models []string `json:"models"`
	} `json:"input_comparison"`
	Reputation *struct {
		Stars           float64 `json:"stars"`
		PopularityShare float64 `json:"popularity_share"`
		RatingBands     []struct {
			Votes int `json:"votes"`
		} `json:"rating_bands"`
	} `json:"reputation"`
}

func (c *Client) FetchHall(ctx context.Context, mode string, maxRate float64, includeBad bool) (HallListResponse, error) {
	st, raw, err := c.apiCall(ctx, http.MethodGet, "/api/v2/public/providers?range=1h&include_media=false&timezone=Asia%2FTaipei", nil)
	if err != nil {
		return HallListResponse{}, err
	}
	if st != 200 {
		return HallListResponse{}, fmt.Errorf("拉取大厅失败 (HTTP %d)", st)
	}
	var resp struct {
		Data struct {
			Items []rawProviderItem `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return HallListResponse{}, err
	}
	rawItems := resp.Data.Items
	hasAvail := false
	hasPSR := false
	for _, it := range rawItems {
		if it.Available {
			hasAvail = true
		}
		if it.ProbeSuccessRate6h != nil {
			hasPSR = true
		}
	}

	minSR := 0.90
	minPSR := 0.80
	if mode == "stable" {
		minSR = 0.98
		minPSR = 0.95
		if maxRate <= 0 {
			maxRate = 0.25
		}
	} else if mode == "clean" {
		minSR = 0.92
		minPSR = 0.85
		if maxRate <= 0 {
			maxRate = 0.22
		}
	} else {
		if maxRate <= 0 {
			maxRate = 0.145
		}
	}

	items := make([]ProviderItem, 0, 40)
	for _, it := range rawItems {
		if it.Platform != "openai" {
			continue
		}
		if it.VisibleInHall != nil && !*it.VisibleInHall {
			continue
		}
		if hasAvail {
			if !it.Available {
				continue
			}
		} else {
			if it.ProbeState == "disabled" || it.ProbeState == "inactive" || it.ProbeState == "unavailable" {
				continue
			}
		}
		if !includeBad && KnownBad[it.GroupID] {
			continue
		}
		if len(it.CatalogueModels) > 0 {
			m63 := it.CatalogueModels["gpt-6.3-astra"]
			if m63 == 0 || m63 == 8 {
				continue
			}
		}
		if it.InputComparison != nil && len(it.InputComparison.Models) > 0 {
			found := false
			for _, m := range it.InputComparison.Models {
				if m == "gpt-6.3-astra" {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		if it.RateMultiplier == nil || *it.RateMultiplier > maxRate {
			continue
		}
		if len(it.MultiplierWarnings) > 0 {
			continue
		}
		detail := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(it.PublicDetail, "\r", ""), "\n", " "))
		if strings.Contains(detail, "不保智商") || strings.Contains(detail, "不保降智") || strings.Contains(detail, "仅支持6.2") || strings.Contains(detail, "无6.3") {
			continue
		}
		sr1 := it.SuccessRates["1h"]
		if sr1 < minSR {
			continue
		}
		psr6 := -1.0
		if it.ProbeSuccessRate6h != nil {
			psr6 = *it.ProbeSuccessRate6h
		}
		if hasPSR && psr6 < minPSR {
			continue
		}

		ttft := 0.0
		if it.RuntimeTrimmedAvgTTFT != nil {
			ttft = *it.RuntimeTrimmedAvgTTFT
		} else if it.ProbeTTFTMs != nil {
			ttft = *it.ProbeTTFTMs
		}
		tps := 0.0
		if it.SummaryTPS != nil {
			tps = *it.SummaryTPS
		} else if it.OutputTPS != nil {
			tps = *it.OutputTPS
		}
		cacheStr := "-"
		cachePct := 0.0
		if it.CacheHitRate != nil {
			cacheStr = fmt.Sprintf("%v", it.CacheHitRate)
			if strings.HasSuffix(cacheStr, "%") {
				if v, err := strconv.ParseFloat(strings.TrimSuffix(cacheStr, "%"), 64); err == nil {
					cachePct = v
				}
			}
		}
		stars := 0.0
		votes := 0
		popPct := 0.0
		if it.Reputation != nil {
			stars = it.Reputation.Stars
			popPct = it.Reputation.PopularityShare * 100.0
			for _, b := range it.Reputation.RatingBands {
				votes += b.Votes
			}
		}
		tag := "NEW"
		if KnownGood[it.GroupID] {
			tag = "GOOD"
		} else if KnownBad[it.GroupID] {
			tag = "BAD"
		}
		items = append(items, ProviderItem{
			GID:       it.GroupID,
			Code:      it.Code,
			Tag:       tag,
			Rate:      *it.RateMultiplier,
			SR1h:      sr1,
			PSR6:      psr6,
			HasPSR6:   it.ProbeSuccessRate6h != nil,
			TTFTMs:    ttft,
			TPS:       tps,
			CacheStr:  cacheStr,
			CachePct:  cachePct,
			Stars:     stars,
			Votes:     votes,
			PopPct:    popPct,
			Detail:    detail,
			Available: it.Available,
		})
	}

	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if mode == "stable" {
			aHigh := a.Votes >= 5 && a.Stars >= 4.0
			bHigh := b.Votes >= 5 && b.Stars >= 4.0
			if aHigh != bHigh {
				return aHigh
			}
			if a.PSR6 != b.PSR6 {
				return a.PSR6 > b.PSR6
			}
			if a.SR1h != b.SR1h {
				return a.SR1h > b.SR1h
			}
			if a.PopPct != b.PopPct {
				return a.PopPct > b.PopPct
			}
			return a.Rate < b.Rate
		}
		if mode == "clean" {
			aGood := a.Tag == "GOOD"
			bGood := b.Tag == "GOOD"
			if aGood != bGood {
				return aGood
			}
			if a.Rate != b.Rate {
				return a.Rate < b.Rate
			}
			return a.CachePct > b.CachePct
		}
		// bargain mode: lowest rate, then SR1h, then cache, then TTFT
		if a.Rate != b.Rate {
			return a.Rate < b.Rate
		}
		if a.SR1h != b.SR1h {
			return a.SR1h > b.SR1h
		}
		if a.CachePct != b.CachePct {
			return a.CachePct > b.CachePct
		}
		at, bt := a.TTFTMs, b.TTFTMs
		if at == 0 {
			at = 999999
		}
		if bt == 0 {
			bt = 999999
		}
		return at < bt
	})

	return HallListResponse{
		Items:          items,
		TotalMatched:   len(items),
		HallProbeBlank: !hasAvail || !hasPSR,
		FetchedAt:      time.Now().Format("15:04:05"),
	}, nil
}
