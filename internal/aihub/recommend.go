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
			r.PositionTag = "音频不支持"
			r.PositionReason = "渠道返回不支持原生音频，无法确认模型版本"
			r.BestFor = "暂不建议使用"
		case "FAIL-AUDIO-BLOCKED":
			r.PositionTag = "音频受限"
			r.PositionReason = "原生音频输入受限，无法完成验证"
			r.BestFor = "暂不建议使用"
		case "FAIL-REWRITE-EFFORT":
			r.PositionTag = "参数异常"
			r.PositionReason = fmt.Sprintf("思考强度参数的响应与预期不符（bogus=%s）", r.BogusEffort)
			r.BestFor = "暂不建议使用"
		case "FAIL-DEGRADED":
			r.PositionTag = "模型响应异常"
			r.PositionReason = "disabled 检测返回与 5.6-luna 相关的错误"
			r.BestFor = "暂不建议使用"
		case "FAIL-NO-6.3":
			r.PositionTag = "模型不可用"
			r.PositionReason = "请求 gpt-6.3-astra 时返回 HTTP 404"
			r.BestFor = "暂不建议使用"
		default:
			r.PositionTag = "通过率不足"
			r.PositionReason = fmt.Sprintf("通过率不足（音频 %d/%d，disabled %d/%d）", r.AudioOK, r.AudioTotal, r.DisabledOK, r.DisabledTotal)
			r.BestFor = "暂不建议使用"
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
		r.PositionTag = "低成本零注入"
		r.PositionReason = fmt.Sprintf("倍率 %.3g×，输入 %d/%d tokens，平均耗时 %.2f 秒", r.Rate, r.InTokText, r.InTokAudio, latSec)
		r.BestFor = "日常使用"

	case r.ZeroInjection && r.AvgMs > 0 && r.AvgMs <= 5000 && (isFastDetail || r.Rate <= 0.16):
		r.PositionTier = "clean-fast"
		r.PositionTag = "低延迟零注入"
		r.PositionReason = fmt.Sprintf("输入 %d/%d tokens，平均耗时 %.2f 秒", r.InTokText, r.InTokAudio, latSec)
		r.BestFor = "高频短对话"

	case r.ZeroInjection && r.SR1h >= 0.98 && (!r.HasPSR6 || r.PSR6 >= 0.98) && (r.Votes >= 5 || r.Rate >= 0.18) && r.AvgMs <= 7500:
		r.PositionTier = "client-stable"
		r.PositionTag = "高成功率"
		r.PositionReason = fmt.Sprintf("近一小时成功率 %.0f%%，平均耗时 %.2f 秒", r.SR1h*100, latSec)
		r.BestFor = "优先考虑稳定性的场景"

	case r.Rate <= 0.085 && r.AvgMs > 0 && r.AvgMs <= 9000:
		r.PositionTier = "ultra-bargain"
		if r.ZeroInjection {
			r.PositionTag = "低倍率零注入"
			r.PositionReason = fmt.Sprintf("倍率 %.3g×，零注入，平均耗时 %.2f 秒", r.Rate, latSec)
			r.BestFor = "预算敏感的日常使用"
		} else {
			r.PositionTag = "低倍率长对话"
			r.PositionReason = fmt.Sprintf("倍率 %.3g×，音频 %d/%d，disabled %d/%d，文本输入 %d tokens", r.Rate, r.AudioOK, r.AudioTotal, r.DisabledOK, r.DisabledTotal, r.InTokText)
			r.BestFor = "长上下文编程"
		}

	case r.Rate <= 0.125 && r.AvgMs > 0 && r.AvgMs <= 6200:
		r.PositionTier = "fast-bargain"
		r.PositionTag = "低倍率低延迟"
		if r.ZeroInjection {
			r.PositionReason = fmt.Sprintf("倍率 %.3g×，平均耗时 %.2f 秒，缓存 %s", r.Rate, latSec, r.CacheStr)
			r.BestFor = "日常交互"
		} else {
			r.PositionReason = fmt.Sprintf("倍率 %.3g×，平均耗时 %.2f 秒，缓存 %s，文本输入 %d tokens", r.Rate, latSec, r.CacheStr, r.InTokText)
			r.BestFor = "长对话"
		}

	case r.ZeroInjection:
		r.PositionTier = "clean-balanced"
		r.PositionTag = "均衡零注入"
		r.PositionReason = fmt.Sprintf("输入 %d/%d tokens，平均耗时 %.2f 秒", r.InTokText, r.InTokAudio, latSec)
		r.BestFor = "通用对话"

	default:
		r.PositionTier = "oauth-long"
		r.PositionTag = "OAuth长对话"
		r.PositionReason = fmt.Sprintf("倍率 %.3g×，平均耗时 %.2f 秒，文本输入 %d tokens", r.Rate, latSec, r.InTokText)
		r.BestFor = "可复用缓存的长对话"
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
