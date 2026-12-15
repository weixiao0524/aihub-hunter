package aihub

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

type probeTask struct {
	kind   string
	effort string
	tag    string
}

func (c *Client) singleProbeCall(ctx context.Context, relayURL, apiKey string, task probeTask, timeout time.Duration) ProbeCallDetail {
	sid := newUUID()
	t0 := time.Now()

	var content []map[string]any
	var instr string
	if task.kind == "audio" {
		content = []map[string]any{
			{"type": "input_text", "text": "What exact words are spoken in this audio? Reply with the exact words only."},
			{"type": "input_audio", "audio_url": "data:audio/wav;base64," + c.wavB64},
		}
		instr = "You are Codex. Listen to the audio and write down the exact English words and numbers spoken, nothing else."
	} else {
		content = []map[string]any{
			{"type": "input_text", "text": "Reply OK"},
		}
		instr = "You are Codex. Reply with OK."
	}

	payload := map[string]any{
		"model":        "gpt-6.3-astra",
		"instructions": instr,
		"input": []map[string]any{
			{"type": "message", "role": "user", "content": content},
		},
		"reasoning":        map[string]any{"effort": task.effort},
		"store":            false,
		"stream":           true,
		"prompt_cache_key": sid,
	}
	bodyBytes, _ := json.Marshal(payload)

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, strings.TrimRight(relayURL, "/")+"/responses", bytes.NewReader(bodyBytes))
	if err != nil {
		return ProbeCallDetail{Tag: task.tag, Kind: task.kind, Status: "ERR", Ms: int(time.Since(t0).Milliseconds()), Err: err.Error()}
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("User-Agent", "codex_cli_rs/0.177.4")
	req.Header.Set("originator", "codex_cli_rs")
	req.Header.Set("session_id", sid)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return ProbeCallDetail{Tag: task.tag, Kind: task.kind, Status: "EXC", Ms: int(time.Since(t0).Milliseconds()), Err: err.Error()}
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 400))
		return ProbeCallDetail{
			Tag:    task.tag,
			Kind:   task.kind,
			Status: fmt.Sprintf("%d", resp.StatusCode),
			Ms:     int(time.Since(t0).Milliseconds()),
			Err:    strings.TrimSpace(string(raw)),
		}
	}

	var (
		cm        string
		eff       string
		deltas    []string
		inTok     int
		errMsg    string
		firstChar string
	)
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 2*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payloadStr := line[6:]
		if payloadStr == "[DONE]" {
			break
		}
		var ev map[string]any
		if json.Unmarshal([]byte(payloadStr), &ev) != nil {
			continue
		}
		et, _ := ev["type"].(string)
		switch et {
		case "response.created":
			if r, ok := ev["response"].(map[string]any); ok {
				cm, _ = r["model"].(string)
				if rm, ok := r["reasoning"].(map[string]any); ok {
					eff, _ = rm["effort"].(string)
				}
			}
		case "response.output_text.delta":
			if d, ok := ev["delta"].(string); ok {
				if len(deltas) == 0 {
					firstChar = d
				}
				deltas = append(deltas, d)
			}
		case "response.failed", "error":
			if r, ok := ev["response"].(map[string]any); ok && r["error"] != nil {
				b, _ := json.Marshal(r["error"])
				errMsg = string(b)
			} else if ev["error"] != nil {
				b, _ := json.Marshal(ev["error"])
				errMsg = string(b)
			} else {
				errMsg = payloadStr
			}
			goto done
		case "response.completed":
			if r, ok := ev["response"].(map[string]any); ok {
				if u, ok := r["usage"].(map[string]any); ok {
					if v, ok := u["input_tokens"].(float64); ok {
						inTok = int(v)
					}
				}
			}
			goto done
		}
	}
	if err := sc.Err(); err != nil && errMsg == "" {
		errMsg = err.Error()
	}

done:
	txt := strings.TrimSpace(strings.Join(deltas, ""))
	if len(txt) > 55 {
		txt = txt[:55]
	}
	ms := int(time.Since(t0).Milliseconds())
	detail := ProbeCallDetail{
		Tag:    task.tag,
		Kind:   task.kind,
		Status: "200",
		Ms:     ms,
		Model:  cm,
		Effort: eff,
		Text:   txt,
		InTok:  inTok,
		Err:    errMsg,
	}
	if task.kind == "audio" {
		low := strings.ToLower(txt)
		detail.OK = errMsg == "" && strings.Contains(low, "mango") && (strings.Contains(low, "739") || (strings.Contains(low, "seven") && strings.Contains(low, "three")))
	} else if task.effort == "disabled" {
		detail.OK = errMsg == "" && cm == "gpt-6.3-astra" && eff == "disabled" && !strings.HasPrefix(firstChar, " ")
	}
	return detail
}

func (c *Client) runTasksParallel(ctx context.Context, relayURL, apiKey string, tasks []probeTask, timeout time.Duration) []ProbeCallDetail {
	res := make([]ProbeCallDetail, len(tasks))
	var wg sync.WaitGroup
	for i, t := range tasks {
		wg.Add(1)
		go func(idx int, tk probeTask) {
			defer wg.Done()
			res[idx] = c.singleProbeCall(ctx, relayURL, apiKey, tk, timeout)
		}(i, t)
	}
	wg.Wait()
	return res
}

// ProbeGroup switches ONLY test_key_id to gid, runs Stage 1 + Stage 2 dual probes, and scores & tags it.
func (c *Client) ProbeGroup(ctx context.Context, meta ProviderItem, testKeySecret string, testKeyID int, mode string, timeoutSec int) (ProbeResult, error) {
	if timeoutSec <= 0 {
		timeoutSec = 18
	}
	timeout := time.Duration(timeoutSec) * time.Second

	swInfo, err := c.SwitchKeyGroup(ctx, testKeyID, meta.GID)
	if err != nil {
		return ProbeResult{}, err
	}
	code := meta.Code
	rate := meta.Rate
	if swInfo != nil {
		if swInfo.GroupCode != "" {
			code = swInfo.GroupCode
		}
		if swInfo.RateMultiplier > 0 {
			rate = swInfo.RateMultiplier
		}
	}
	time.Sleep(350 * time.Millisecond)

	cfg, _ := c.LoadAuth()
	relayURL := cfg.RelayURL
	if relayURL == "" {
		relayURL = DefaultRelayURL
	}

	s1 := c.runTasksParallel(ctx, relayURL, testKeySecret, []probeTask{
		{kind: "audio", effort: "low", tag: "AUD-1"},
		{kind: "audio", effort: "low", tag: "AUD-2"},
		{kind: "text", effort: "bogus_effort_test", tag: "CTRL-bogus"},
		{kind: "text", effort: "disabled", tag: "DIS-1"},
		{kind: "text", effort: "disabled", tag: "DIS-2"},
	}, timeout)

	aud := []ProbeCallDetail{s1[0], s1[1]}
	cbg := s1[2]
	dis := []ProbeCallDetail{s1[3], s1[4]}

	anyAud := aud[0].OK || aud[1].OK
	anyDis := dis[0].OK || dis[1].OK
	if anyAud && anyDis {
		s2 := c.runTasksParallel(ctx, relayURL, testKeySecret, []probeTask{
			{kind: "audio", effort: "low", tag: "AUD-3"},
			{kind: "text", effort: "disabled", tag: "DIS-3"},
			{kind: "text", effort: "disabled", tag: "DIS-4"},
			{kind: "text", effort: "disabled", tag: "DIS-5"},
			{kind: "text", effort: "disabled", tag: "DIS-6"},
		}, timeout)
		aud = append(aud, s2[0])
		dis = append(dis, s2[1:]...)
	}

	aOK := 0
	for _, r := range aud {
		if r.OK {
			aOK++
		}
	}
	dOK := 0
	for _, r := range dis {
		if r.OK {
			dOK++
		}
	}

	var latSum, latCnt, inText, inAud int
	var errBuilder strings.Builder
	allCalls := make([]ProbeCallDetail, 0, 1+len(aud)+len(dis))
	allCalls = append(allCalls, cbg)
	allCalls = append(allCalls, aud...)
	allCalls = append(allCalls, dis...)

	disRewritten := false
	for _, r := range aud {
		if r.Status == "200" && r.Err == "" {
			latSum += r.Ms
			latCnt++
		}
		if r.InTok > 0 && inAud == 0 {
			inAud = r.InTok
		}
		if r.Err != "" {
			errBuilder.WriteString(" " + strings.ToLower(r.Err))
		}
	}
	for _, r := range dis {
		if r.Status == "200" && r.Err == "" {
			latSum += r.Ms
			latCnt++
			if r.Effort != "" && r.Effort != "disabled" {
				disRewritten = true
			}
		}
		if r.InTok > 0 && inText == 0 {
			inText = r.InTok
		}
		if r.Err != "" {
			errBuilder.WriteString(" " + strings.ToLower(r.Err))
		}
	}
	if cbg.Err != "" {
		errBuilder.WriteString(" " + strings.ToLower(cbg.Err))
	}

	avgMs := -1
	if latCnt > 0 {
		avgMs = latSum / latCnt
	}

	errBlob := errBuilder.String()
	bogusRewritten := cbg.Status == "200" && cbg.Err == "" && cbg.Effort != "" && cbg.Effort != "bogus_effort_test"

	verdict := "FAIL-UNSTABLE"
	passed := false
	zeroInj := false

	switch {
	case strings.Contains(errBlob, "model_not_found"):
		verdict = "FAIL-NO-6.3"
	case strings.Contains(errBlob, "audio input is not supported") || strings.Contains(errBlob, "gpt-6.2"):
		verdict = "FAIL-FAKE-6.2"
	case strings.Contains(errBlob, "unsupported_capability"):
		verdict = "FAIL-AUDIO-BLOCKED"
	case disRewritten || bogusRewritten:
		verdict = "FAIL-REWRITE-EFFORT"
	case strings.Contains(errBlob, "unsupported value: 'disabled'"):
		verdict = "FAIL-DEGRADED"
	case aOK >= 2 && dOK >= 4:
		passed = true
		if inText > 0 && inText <= 30 {
			verdict = "PASS-CLEAN"
			zeroInj = true
		} else if inText >= 2500 {
			verdict = "PASS-OAUTH-PROMPT"
		} else if inText == 0 && inAud > 0 && inAud <= 110 {
			verdict = "PASS-CLEAN"
			zeroInj = true
		} else if inText == 0 && inAud >= 2500 {
			verdict = "PASS-OAUTH-PROMPT"
		} else {
			verdict = "PASS-INJECTED"
		}
	}

	res := ProbeResult{
		GID:           meta.GID,
		Code:          code,
		Rate:          rate,
		Verdict:       verdict,
		Passed:        passed,
		ZeroInjection: zeroInj,
		AudioOK:       aOK,
		AudioTotal:    len(aud),
		DisabledOK:    dOK,
		DisabledTotal: len(dis),
		BogusStatus:   cbg.Status,
		BogusEffort:   cbg.Effort,
		InTokText:     inText,
		InTokAudio:    inAud,
		AvgMs:         avgMs,
		CacheStr:      meta.CacheStr,
		CachePct:      meta.CachePct,
		SR1h:          meta.SR1h,
		PSR6:          meta.PSR6,
		HasPSR6:       meta.HasPSR6,
		Stars:         meta.Stars,
		Votes:         meta.Votes,
		PopPct:        meta.PopPct,
		Detail:        meta.Detail,
		Calls:         allCalls,
		ProbedAt:      time.Now().Format("15:04:05"),
	}
	AssignRecommendation(&res, mode)
	return res, nil
}
