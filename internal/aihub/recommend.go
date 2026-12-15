package aihub

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// AssignRecommendation computes a mode-aware score AND a clear Chinese "推荐定位" tag + reason.
func AssignRecommendation(r *ProbeResult, mode string) {
	if !r.Passed {
		r.PositionTier = "fail"
		r.Score = 0
		switch r.Verdict {
		case "FAIL-FAKE-6.2":
			r.PositionTag = "❌ 假 6.3（6.2 冒充）"
			r.PositionReason = "原生音频报不支持，实锤用 6.2 冒充 6.3-Astra"
			r.BestFor = "直接避坑"
		case "FAIL-AUDIO-BLOCKED":
			r.PositionTag = "❌ 屏蔽音频能力"
			r.PositionReason = "中转网关拦截原生音频输入，无法核验真伪且能力残缺"
			r.BestFor = "直接避坑"
		case "FAIL-REWRITE-EFFORT":
			r.PositionTag = "❌ 偷改思考强度"
			r.PositionReason = fmt.Sprintf("上游将 disabled/bogus 改写（bogus=%s），无法防降智", r.BogusEffort)
			r.BestFor = "直接避坑"
		case "FAIL-DEGRADED":
			r.PositionTag = "❌ 风控降智池"
			r.PositionReason = "disabled 探针触发 5.6-luna 降智报错"
			r.BestFor = "直接避坑"
		case "FAIL-NO-6.3":
			r.PositionTag = "❌ 不支持 6.3 (404)"
			r.PositionReason = "该分组未上架 gpt-6.3-astra 模型"
			r.BestFor = "直接避坑"
		default:
			r.PositionTag = "❌ 不稳定/超时淘汰"
			r.PositionReason = fmt.Sprintf("通过率不足（音频 %d/%d，disabled %d/%d）", r.AudioOK, r.AudioTotal, r.DisabledOK, r.DisabledTotal)
			r.BestFor = "暂不建议"
		}
		return
	}

	// Passed channels: calculate composite score tailored to mode
	passRatio := (float64(r.AudioOK)/math.Max(1, float64(r.AudioTotal)) + float64(r.DisabledOK)/math.Max(1, float64(r.DisabledTotal))) / 2.0
	latSec := float64(r.AvgMs) / 1000.0
	if latSec <= 0 {
		latSec = 10.0
	}
	priceScore := math.Max(0, 100.0-(r.Rate/0.25)*75.0) // 0.075x => ~77.5, 0.22x => ~34
	speedScore := math.Max(0, 100.0-latSec*8.0)         // 3.5s => 72, 10s => 20
	cacheScore := r.CachePct
	if cacheScore == 0 {
		cacheScore = 75
	}
	srScore := r.SR1h * 100.0
	if srScore == 0 {
		srScore = 95
	}
	psrScore := 92.0
	if r.HasPSR6 {
		psrScore = r.PSR6 * 100.0
	}
	cleanBonus := 0.0
	if r.ZeroInjection {
		cleanBonus = 18.0
	}
	repBonus := math.Min(12.0, float64(r.Votes)*0.6) + math.Max(0, r.Stars-3.5)*3.0

	switch mode {
	case "stable":
		r.Score = passRatio*25 + srScore*0.20 + psrScore*0.20 + speedScore*0.18 + cacheScore*0.10 + cleanBonus*1.2 + repBonus
	case "clean":
		r.Score = passRatio*25 + priceScore*0.28 + speedScore*0.22 + cacheScore*0.12 + cleanBonus*2.0
	default: // bargain
		r.Score = passRatio*25 + priceScore*0.38 + speedScore*0.18 + cacheScore*0.14 + cleanBonus*0.75 + repBonus*0.3
	}
	r.Score = math.Round(r.Score*10) / 10

	isFastDetail := strings.Contains(strings.ToLower(r.Detail), "fast")

	// Assign crisp Chinese positioning tag ("推荐定位")
	switch {
	case r.ZeroInjection && r.Rate <= 0.11 && r.AvgMs > 0 && r.AvgMs <= 6000:
		r.PositionTier = "ultra-bargain"
		r.PositionTag = "🏆 零注入捡漏神盘"
		r.PositionReason = fmt.Sprintf("仅 %.3gx + 零注入(in=%d/%d) + 实测 %.2fs，价格与纯净度双天花板", r.Rate, r.InTokText, r.InTokAudio, latSec)
		r.BestFor = "日常主力 / 全场景通吃"

	case r.ZeroInjection && r.AvgMs > 0 && r.AvgMs <= 5000 && (isFastDetail || r.Rate <= 0.16):
		r.PositionTier = "clean-fast"
		r.PositionTag = "🚀 零注入极速 Fast"
		r.PositionReason = fmt.Sprintf("零注入(in=%d/%d) + 实测仅 %.2fs，吐字快且短对话不浪费 Token", r.InTokText, r.InTokAudio, latSec)
		r.BestFor = "高频短交互 / 追求秒回"

	case r.ZeroInjection && r.SR1h >= 0.98 && (!r.HasPSR6 || r.PSR6 >= 0.98) && (r.Votes >= 5 || r.Rate >= 0.18) && r.AvgMs <= 7500:
		r.PositionTier = "client-stable"
		r.PositionTag = "🛡️ 客户长期稳健盘"
		r.PositionReason = fmt.Sprintf("零注入满血 + 成功率 %.0f%% + %.2fs 低延迟，适合交付客户长期不断线", r.SR1h*100, latSec)
		r.BestFor = "客户交付 / 生产主力"

	case r.Rate <= 0.085 && r.AvgMs > 0 && r.AvgMs <= 9000:
		r.PositionTier = "ultra-bargain"
		if r.ZeroInjection {
			r.PositionTag = "🥇 极致超低价首选"
			r.PositionReason = fmt.Sprintf("超低倍率 %.3gx + 零注入 + %.2fs，性价比拉满", r.Rate, latSec)
			r.BestFor = "个人日常极致省钱"
		} else {
			r.PositionTag = "🥇 极限低价长对话王"
			r.PositionReason = fmt.Sprintf("仅 %.3gx（音频 %d/%d·disabled %d/%d），带 ~%d 默认 Codex 提示词，高缓存下极省", r.Rate, r.AudioOK, r.AudioTotal, r.DisabledOK, r.DisabledTotal, r.InTokText)
			r.BestFor = "Codex 长上下文写代码"
		}

	case r.Rate <= 0.125 && r.AvgMs > 0 && r.AvgMs <= 6200:
		r.PositionTier = "fast-bargain"
		r.PositionTag = "⚡ 低价高缓快盘"
		if r.ZeroInjection {
			r.PositionReason = fmt.Sprintf("%.3gx + 零注入 + %.2fs 快响应，缓存 %s", r.Rate, latSec, r.CacheStr)
			r.BestFor = "个人主力兼顾速度"
		} else {
			r.PositionReason = fmt.Sprintf("%.3gx + %.2fs 快响应 + 缓存 %s（OAuth 提示词池 in=%d）", r.Rate, latSec, r.CacheStr, r.InTokText)
			r.BestFor = "Codex 长对话提速省钱"
		}

	case r.ZeroInjection:
		r.PositionTier = "clean-balanced"
		r.PositionTag = "💎 零注入综合均衡"
		r.PositionReason = fmt.Sprintf("零注入真 6.3(in=%d/%d) + 实测 %.2fs，长短对话均无额外 Token 损耗", r.InTokText, r.InTokAudio, latSec)
		r.BestFor = "通用主力 / 备用容灾"

	default:
		r.PositionTier = "oauth-long"
		r.PositionTag = "📦 OAuth 长对话省钱池"
		r.PositionReason = fmt.Sprintf("满血真 6.3（%.3gx，%.2fs），带 ~%d 默认系统提示词，高缓存复用划算", r.Rate, latSec, r.InTokText)
		r.BestFor = "Codex 长会话复用（短单轮不推荐）"
	}
}

// RankAndRecommend sorts results best-first and returns the #1 winner + summary explanation.
func RankAndRecommend(results []ProbeResult, mode string) ([]ProbeResult, *ProbeResult, string) {
	sorted := make([]ProbeResult, len(results))
	copy(sorted, results)
	sort.Slice(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.Passed != b.Passed {
			return a.Passed
		}
		if mode == "clean" && a.ZeroInjection != b.ZeroInjection {
			return a.ZeroInjection
		}
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if a.Rate != b.Rate {
			return a.Rate < b.Rate
		}
		return a.AvgMs < b.AvgMs
	})

	if len(sorted) == 0 || !sorted[0].Passed {
		return sorted, nil, "本轮实测暂无通过双探针的渠道，建议放宽倍率上限或换时段重测。"
	}
	w := sorted[0]
	reason := fmt.Sprintf(
		"综合推荐 %s (%d, %.3gx) — 定位【%s】：音频 %d/%d、disabled %d/%d、均耗 %.2fs、缓存 %s。%s",
		w.Code, w.GID, w.Rate, w.PositionTag,
		w.AudioOK, w.AudioTotal, w.DisabledOK, w.DisabledTotal,
		float64(w.AvgMs)/1000.0, w.CacheStr, w.PositionReason,
	)
	return sorted, &w, reason
}
