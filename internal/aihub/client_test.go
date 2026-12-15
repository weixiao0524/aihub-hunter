package aihub

import (
	"context"
	"testing"
	"time"
)

func TestAssignRecommendationAndRank(t *testing.T) {
	samples := []ProbeResult{
		{GID: 794, Code: "S108-Mix-2", Rate: 0.075, Verdict: "PASS-OAUTH-PROMPT", Passed: true, ZeroInjection: false, AudioOK: 3, AudioTotal: 3, DisabledOK: 6, DisabledTotal: 6, InTokText: 3483, AvgMs: 7390, CacheStr: "88.8%", CachePct: 88.8, SR1h: 0.99, Stars: 4.1, Votes: 11},
		{GID: 501, Code: "S057-Mix", Rate: 0.144, Verdict: "PASS-CLEAN", Passed: true, ZeroInjection: true, AudioOK: 3, AudioTotal: 3, DisabledOK: 6, DisabledTotal: 6, InTokText: 21, InTokAudio: 94, AvgMs: 3650, CacheStr: "91.1%", CachePct: 91.1, SR1h: 1.0, Detail: "已开免费fast"},
		{GID: 506, Code: "S067-Pro-2", Rate: 0.22, Verdict: "PASS-CLEAN", Passed: true, ZeroInjection: true, AudioOK: 3, AudioTotal: 3, DisabledOK: 5, DisabledTotal: 6, InTokText: 21, InTokAudio: 94, AvgMs: 4730, CacheStr: "94%", CachePct: 94, SR1h: 1.0, PSR6: 1.0, HasPSR6: true, Votes: 33, Stars: 3.8},
		{GID: 439, Code: "S044-BugTeam", Rate: 0.08, Verdict: "FAIL-FAKE-6.2", Passed: false},
	}
	for i := range samples {
		AssignRecommendation(&samples[i], "bargain")
		if samples[i].PositionTag == "" || samples[i].PositionReason == "" {
			t.Fatalf("missing positioning on %s", samples[i].Code)
		}
		t.Logf("%s (%gx) => [%s] score=%.1f | %s", samples[i].Code, samples[i].Rate, samples[i].PositionTag, samples[i].Score, samples[i].PositionReason)
	}
	ranked, winner, reason := RankAndRecommend(samples, "bargain")
	if winner == nil || !winner.Passed {
		t.Fatalf("expected passing winner, got %+v", winner)
	}
	if ranked[len(ranked)-1].GID != 439 {
		t.Fatalf("expected failed channel last, got %d", ranked[len(ranked)-1].GID)
	}
	t.Logf("Winner: %s | %s", winner.Code, reason)
}

func TestLiveStatusAndHall(t *testing.T) {
	c := NewClient("")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	st := c.GetDashboardStatus(ctx)
	if !st.Connected {
		t.Fatalf("expected connected dashboard status, got err=%s", st.Error)
	}
	t.Logf("Connected! balance=$%.4f main=%+v usageCache=%.1f%%", st.BalanceUSD, st.MainKey, st.Usage.CacheHitPct)

	hall, err := c.FetchHall(ctx, "bargain", 0.145, false)
	if err != nil {
		t.Fatalf("FetchHall failed: %v", err)
	}
	if len(hall.Items) == 0 {
		t.Fatalf("expected non-empty hall items")
	}
	t.Logf("Hall fetched: %d items (probeBlank=%v), top1=%s(%d, %.3gx)", hall.TotalMatched, hall.HallProbeBlank, hall.Items[0].Code, hall.Items[0].GID, hall.Items[0].Rate)
}
