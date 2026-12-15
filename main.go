package main

import (
	"context"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"aihub-hunter/internal/aihub"
	"github.com/egoist/mygo"
)

//go:embed assets/secret_probe.wav
var secretProbeWav []byte

// HuntProgress streams real-time scan/probe updates to the frontend.
var HuntProgress = mygo.NewEvent[aihub.HuntProgressEvent]("huntProgress")

// HunterService exposes browser-free AIHub scanning, dual-probing, recommendation,
// and key switching methods to the MyGo TypeScript frontend.
type HunterService struct {
	client *aihub.Client
	mu     sync.Mutex
	win    *mygo.Window
	cancel context.CancelFunc
	// loginCancel stops the sign-in window's wait while one is open.
	loginCancel context.CancelFunc
}

func NewHunterService() *HunterService {
	b64 := base64.StdEncoding.EncodeToString(secretProbeWav)
	return &HunterService{
		client: aihub.NewClient(b64),
	}
}

func (s *HunterService) setWindow(w *mygo.Window) {
	s.mu.Lock()
	s.win = w
	s.mu.Unlock()
}

func (s *HunterService) emit(ev aihub.HuntProgressEvent) {
	s.mu.Lock()
	w := s.win
	s.mu.Unlock()
	if w != nil {
		_ = HuntProgress.Emit(w, ev)
	}
}

// GetStatus returns current account auth status, balance, main/test key bindings, and recent usage.
func (s *HunterService) GetStatus() aihub.DashboardStatus {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return s.client.GetDashboardStatus(ctx)
}

// RefreshAuth forces a refresh_token rotation and returns updated status.
func (s *HunterService) RefreshAuth() (aihub.DashboardStatus, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := s.client.RefreshLocked(ctx, true); err != nil {
		return aihub.DashboardStatus{Connected: false, Error: err.Error()}, err
	}
	return s.client.GetDashboardStatus(ctx), nil
}

// SaveSettings is the advanced, manual path: it verifies a pasted refresh_token with the server
// and keeps it only if accepted, so a bad paste never replaces a working login. Key IDs are
// optional (0 keeps the stored value); ordinary users pick keys by name with SelectKeys.
func (s *HunterService) SaveSettings(payload aihub.SettingsPayload) (aihub.DashboardStatus, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if strings.TrimSpace(payload.RefreshToken) != "" {
		if err := s.client.AdoptRefreshToken(ctx, payload.RefreshToken); err != nil {
			return aihub.DashboardStatus{Connected: false, Error: err.Error(), NeedLogin: errors.Is(err, aihub.ErrNeedLogin)}, err
		}
	}
	if payload.MainKeyID > 0 || payload.TestKeyID > 0 {
		if err := s.client.UpdateSettings(aihub.SettingsPayload{MainKeyID: payload.MainKeyID, TestKeyID: payload.TestKeyID}); err != nil {
			return aihub.DashboardStatus{Connected: false, Error: err.Error()}, err
		}
	}
	return s.client.GetDashboardStatus(ctx), nil
}

// loginTimeout is how long the sign-in window may stay open.
const loginTimeout = 10 * time.Minute

// LoginWithBrowser opens the AIHub website's own sign-in page in a window and waits for the
// user to sign in the way they always do (password, Linux.do, two-factor...). It then takes the
// resulting login over, so nobody has to find a token by hand and this app never sees a password.
// Closing the window or CancelLogin ends the wait without an error; SignedIn is then false.
func (s *HunterService) LoginWithBrowser() (aihub.LoginResult, error) {
	s.mu.Lock()
	if s.loginCancel != nil {
		s.mu.Unlock()
		return aihub.LoginResult{}, errors.New("登录窗口已经打开，请在那个窗口里完成登录")
	}
	parent := s.win
	ctx, cancel := context.WithTimeout(context.Background(), loginTimeout)
	s.loginCancel = cancel
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.loginCancel = nil
		s.mu.Unlock()
		cancel()
	}()

	result := func(signedIn bool) aihub.LoginResult {
		sctx, scancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer scancel()
		return aihub.LoginResult{SignedIn: signedIn, Status: s.client.GetDashboardStatus(sctx)}
	}

	// An in-memory session: nothing of the sign-in stays inside this app afterwards. The page is
	// a remote origin, so it cannot call this app's bound methods.
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:     "登录 AIHub",
		Width:     520,
		Height:    760,
		MinWidth:  420,
		MinHeight: 520,
		Parent:    parent,
		URL:       s.client.SiteURL() + "/login",
		Page:      mygo.PageOptions{Session: mygo.NewEphemeralSession()},
	})
	defer win.Destroy()
	closed := make(chan struct{})
	var closeOnce sync.Once
	win.OnClosed(func() { closeOnce.Do(func() { close(closed) }) })

	script := aihub.TokenProbeScript(s.client.SiteOrigins())
	tick := time.NewTicker(1200 * time.Millisecond)
	defer tick.Stop()
	signedInWithoutToken := 0
	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return result(false), errors.New("等待登录超时，请重新点击「登录 AIHub」")
			}
			return result(false), nil
		case <-closed:
			return result(false), nil
		case <-tick.C:
		}

		v, err := win.Page().EvalContext(ctx, script)
		if err != nil {
			continue // the page was navigating
		}
		probe := aihub.ParseTokenProbe(v)
		switch {
		case !probe.OnSite:
			signedInWithoutToken = 0
		case probe.Refresh != "":
			actx, acancel := context.WithTimeout(context.Background(), 30*time.Second)
			err := s.client.AdoptRefreshToken(actx, probe.Refresh)
			acancel()
			if err != nil {
				return aihub.LoginResult{Status: aihub.DashboardStatus{Error: err.Error()}}, err
			}
			win.Close()
			if parent != nil {
				parent.Focus()
			}
			return result(true), nil
		case probe.SignedIn:
			// Signed in but the page keeps no token we can read; say so rather than wait forever.
			if signedInWithoutToken++; signedInWithoutToken >= 6 {
				return result(false), errors.New("已经登录，但没能自动取得登录信息。请在「连接设置 → 高级」里手动粘贴 refresh_token")
			}
		}
	}
}

// CancelLogin ends a pending LoginWithBrowser wait and closes its window.
func (s *HunterService) CancelLogin() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loginCancel != nil {
		s.loginCancel()
		return true
	}
	return false
}

// DetectKeys lists the account's API keys by name and suggests which one is for daily use and
// which one is for testing, so nobody has to know a key ID. Nothing is saved until SelectKeys.
func (s *HunterService) DetectKeys() (aihub.KeySetup, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.client.DetectKeys(ctx)
}

// SelectKeys saves the chosen daily-use (main) and test keys after validating them.
func (s *HunterService) SelectKeys(mainKeyID, testKeyID int) (aihub.DashboardStatus, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := s.client.SelectKeys(ctx, mainKeyID, testKeyID); err != nil {
		return aihub.DashboardStatus{}, err
	}
	return s.client.GetDashboardStatus(ctx), nil
}

// OpenSite opens the AIHub website in the default browser, for things only the website can do
// (such as creating another API key).
func (s *HunterService) OpenSite() error {
	return mygo.Shell.OpenExternal(s.client.SiteURL())
}

// FetchHall previews live filtered OpenAI GPT-6.3-Astra candidates without running probes.
func (s *HunterService) FetchHall(mode string, maxRate float64, includeBad bool) (aihub.HallListResponse, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	return s.client.FetchHall(ctx, mode, maxRate, includeBad)
}

// ListKeys lists active API keys (with secrets masked).
func (s *HunterService) ListKeys() ([]aihub.KeyInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return s.client.ListKeys(ctx)
}

// SwitchMainKey switches the main key (lkm) to the specified group ID.
func (s *HunterService) SwitchMainKey(groupID int) (*aihub.KeyInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return s.client.SwitchKeyGroup(ctx, 0, groupID)
}

// GetUsage returns recent cache hit rate and TTFT statistics for the main key.
func (s *HunterService) GetUsage(limit int) (aihub.UsageSummary, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return s.client.GetUsage(ctx, 0, limit)
}

// CancelHunt cancels an in-progress hunt/probe run.
func (s *HunterService) CancelHunt() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
		return true
	}
	return false
}

// ProbeOne runs the full 2-stage dual probe on a single group ID and returns its positioning analysis.
func (s *HunterService) ProbeOne(gid int, mode string) (aihub.ProbeResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if mode == "" {
		mode = "bargain"
	}
	tkSecret, tkID, err := s.client.GetTestKeySecret(ctx)
	if err != nil {
		return aihub.ProbeResult{}, err
	}
	meta := aihub.ProviderItem{GID: gid, Code: fmt.Sprintf("GID-%d", gid), CacheStr: "-"}
	if hall, err := s.client.FetchHall(ctx, "all", 10.0, true); err == nil {
		for _, it := range hall.Items {
			if it.GID == gid {
				meta = it
				break
			}
		}
	}
	return s.client.ProbeGroup(ctx, meta, tkSecret, tkID, mode, 18)
}

// RunHunt fetches live candidates, runs dual probes sequentially (parallel inside each channel),
// assigns recommendation positioning to every channel, and optionally auto-switches the main key.
func (s *HunterService) RunHunt(opts aihub.HuntOptions) (aihub.HuntSummary, error) {
	if opts.Mode == "" {
		opts.Mode = "bargain"
	}
	if opts.TopN <= 0 {
		opts.TopN = 6
	}
	if opts.TimeoutSec <= 0 {
		opts.TimeoutSec = 18
	}

	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.cancel = nil
		s.mu.Unlock()
		cancel()
	}()

	runID := fmt.Sprintf("run-%d", time.Now().UnixMilli())
	startedAt := time.Now().Format("15:04:05")

	s.emit(aihub.HuntProgressEvent{
		RunID:   runID,
		Phase:   "fetching",
		Message: "正在拉取 AIHub 最新全量渠道并筛选候选...",
	})

	hall, err := s.client.FetchHall(ctx, opts.Mode, opts.MaxRate, opts.IncludeBad)
	if err != nil {
		s.emit(aihub.HuntProgressEvent{RunID: runID, Phase: "error", Message: err.Error()})
		return aihub.HuntSummary{}, err
	}

	var candidates []aihub.ProviderItem
	if len(opts.CustomGIDs) > 0 {
		byID := make(map[int]aihub.ProviderItem, len(hall.Items))
		for _, it := range hall.Items {
			byID[it.GID] = it
		}
		if fullHall, err := s.client.FetchHall(ctx, "all", 10.0, true); err == nil {
			for _, it := range fullHall.Items {
				byID[it.GID] = it
			}
		}
		for _, gid := range opts.CustomGIDs {
			if it, ok := byID[gid]; ok {
				candidates = append(candidates, it)
			} else {
				candidates = append(candidates, aihub.ProviderItem{GID: gid, Code: fmt.Sprintf("GID-%d", gid), CacheStr: "-"})
			}
		}
	} else {
		limit := opts.TopN
		if limit > len(hall.Items) {
			limit = len(hall.Items)
		}
		candidates = hall.Items[:limit]
	}

	if len(candidates) == 0 {
		msg := "没有符合筛选条件的候选分组，可尝试放宽最高倍率。"
		s.emit(aihub.HuntProgressEvent{RunID: runID, Phase: "done", Message: msg})
		return aihub.HuntSummary{
			RunID:           runID,
			Mode:            opts.Mode,
			HallProbeBlank:  hall.HallProbeBlank,
			StartedAt:       startedAt,
			FinishedAt:      time.Now().Format("15:04:05"),
			RecommendReason: msg,
		}, nil
	}

	tkSecret, tkID, err := s.client.GetTestKeySecret(ctx)
	if err != nil {
		s.emit(aihub.HuntProgressEvent{RunID: runID, Phase: "error", Message: err.Error()})
		return aihub.HuntSummary{}, err
	}

	results := make([]aihub.ProbeResult, 0, len(candidates))
	passedCount := 0

	for i, cand := range candidates {
		if ctx.Err() != nil {
			break
		}
		s.emit(aihub.HuntProgressEvent{
			RunID:   runID,
			Phase:   "probing",
			Current: i + 1,
			Total:   len(candidates),
			Message: fmt.Sprintf("(%d/%d) 正在双探针实测 %s (%d, %.3gx)...", i+1, len(candidates), cand.Code, cand.GID, cand.Rate),
		})

		res, pErr := s.client.ProbeGroup(ctx, cand, tkSecret, tkID, opts.Mode, opts.TimeoutSec)
		if pErr != nil {
			res = aihub.ProbeResult{
				GID:            cand.GID,
				Code:           cand.Code,
				Rate:           cand.Rate,
				Verdict:        "FAIL-UNSTABLE",
				Passed:         false,
				CacheStr:       cand.CacheStr,
				SR1h:           cand.SR1h,
				PSR6:           cand.PSR6,
				HasPSR6:        cand.HasPSR6,
				PositionTag:    "探测异常",
				PositionTier:   "fail",
				PositionReason: pErr.Error(),
				BestFor:        "稍后重试",
				ProbedAt:       time.Now().Format("15:04:05"),
			}
		}
		if res.Passed {
			passedCount++
		}
		results = append(results, res)
		cp := res
		s.emit(aihub.HuntProgressEvent{
			RunID:   runID,
			Phase:   "result",
			Current: i + 1,
			Total:   len(candidates),
			Message: fmt.Sprintf("%s (%d) => %s", res.Code, res.GID, res.PositionTag),
			Latest:  &cp,
		})
	}

	ranked, winner, reason := aihub.RankAndRecommend(results, opts.Mode)
	summary := aihub.HuntSummary{
		RunID:           runID,
		Mode:            opts.Mode,
		HallProbeBlank:  hall.HallProbeBlank,
		StartedAt:       startedAt,
		FinishedAt:      time.Now().Format("15:04:05"),
		TotalProbed:     len(ranked),
		PassedCount:     passedCount,
		Results:         ranked,
		Recommended:     winner,
		RecommendReason: reason,
	}

	if opts.AutoSwitch && winner != nil && ctx.Err() == nil {
		s.emit(aihub.HuntProgressEvent{
			RunID:   runID,
			Phase:   "switching",
			Current: len(candidates),
			Total:   len(candidates),
			Message: fmt.Sprintf("正在自动将主 Key 切换到最优推荐 %s (%d)...", winner.Code, winner.GID),
		})
		sw, swErr := s.client.SwitchKeyGroup(ctx, 0, winner.GID)
		if swErr == nil && sw != nil {
			summary.AutoSwitched = true
			summary.SwitchedKey = sw
			s.emit(aihub.HuntProgressEvent{
				RunID:      runID,
				Phase:      "done",
				Current:    len(candidates),
				Total:      len(candidates),
				Message:    fmt.Sprintf("已自动切换主 Key → %s (%d, %.3gx)", sw.GroupCode, sw.GroupID, sw.RateMultiplier),
				SwitchedTo: sw,
			})
			return summary, nil
		}
	}

	s.emit(aihub.HuntProgressEvent{
		RunID:   runID,
		Phase:   "done",
		Current: len(candidates),
		Total:   len(candidates),
		Message: fmt.Sprintf("分析完成：共实测 %d 个分组，%d 个通过双探针", len(ranked), passedCount),
	})
	return summary, nil
}

func main() {
	svc := NewHunterService()
	mygo.Bind(svc)

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:           "AIHub Hunter · GPT-6.3-Astra",
			Width:           1120,
			Height:          760,
			MinWidth:        820,
			MinHeight:       560,
			BackgroundColor: "light-dark(#f5f7fb, #0d1016)",
			StateKey:        "aihub-hunter-main",
			URL:             "/",
		})
		svc.setWindow(win)
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
