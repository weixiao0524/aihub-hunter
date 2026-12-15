package aihub

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sync"
)

// testNamePattern matches key names that suggest a key meant for testing.
var testNamePattern = regexp.MustCompile(`(?i)test|测试|probe|探针|检测|hunter|debug`)

// maxUsageLookups bounds the per-key usage requests made while suggesting keys.
const maxUsageLookups = 12

// DetectKeys reads the account's keys and suggests which one is for daily use and which one
// is for testing, so nobody has to look up key IDs. Nothing is saved here.
func (c *Client) DetectKeys(ctx context.Context) (KeySetup, error) {
	cfg, _ := c.LoadAuth()
	raw, err := c.fetchRawKeys(ctx)
	if err != nil {
		return KeySetup{}, err
	}
	choices := make([]KeyChoice, len(raw))
	for i, k := range raw {
		info := rawToKeyInfo(k, 0, 0)
		choices[i] = KeyChoice{
			ID:             info.ID,
			Name:           info.Name,
			MaskedKey:      info.MaskedKey,
			GroupID:        info.GroupID,
			GroupCode:      info.GroupCode,
			RateMultiplier: info.RateMultiplier,
			LooksLikeTest:  testNamePattern.MatchString(info.Name),
			UsageCount:     -1, // unknown until the lookup below succeeds
		}
	}

	// A key that has usage records is very likely the one used day to day. A key whose usage
	// could not be read stays at -1 (unknown) and is never treated as "unused".
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i := range choices {
		if i >= maxUsageLookups {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			if u, err := c.GetUsage(ctx, choices[i].ID, 30); err == nil {
				choices[i].UsageCount = u.RequestCount
			}
		}(i)
	}
	wg.Wait()

	return SuggestKeys(choices, cfg.MainKeyID, cfg.TestKeyID), nil
}

// SuggestKeys proposes a main (daily use) and test (scan only) key. It is deliberately
// cautious about the test key: scans keep switching that key's group, so it must never be the
// key someone relies on. When there is no clear answer it leaves the choice empty.
func SuggestKeys(keys []KeyChoice, currentMain, currentTest int) KeySetup {
	setup := KeySetup{Keys: keys}
	byID := make(map[int]KeyChoice, len(keys))
	for _, k := range keys {
		byID[k.ID] = k
	}
	_, mainOK := byID[currentMain]
	_, testOK := byID[currentTest]

	// An existing, still valid choice is kept as it is.
	if mainOK && testOK && currentMain != currentTest {
		setup.MainKeyID, setup.TestKeyID, setup.Confident = currentMain, currentTest, true
		setup.Message = "当前使用的就是你之前选择的 Key。"
		return setup
	}

	switch {
	case len(keys) == 0:
		setup.NeedMoreKeys = true
		setup.Message = "你的账号下还没有可用的 API Key。请先到 AIHub 网站创建两个 Key：一个日常使用，一个专门用来测试。"
		return setup
	case len(keys) == 1:
		setup.NeedMoreKeys = true
		setup.MainKeyID = keys[0].ID
		setup.Message = "你的账号目前只有 1 个 Key。检测渠道时会反复切换测试 Key 的分组，所以需要另外一个专用测试 Key。请先到 AIHub 网站再创建一个（名字随意，比如 test），然后回来点「重新读取」。"
		return setup
	}

	isTest := func(k KeyChoice) bool { return k.LooksLikeTest }

	// Daily-use key: keep a valid current one, else the one clearly used the most.
	main := 0
	if mainOK {
		main = currentMain
	} else {
		best, second := KeyChoice{}, 0
		for _, k := range keys {
			if isTest(k) || k.UsageCount <= 0 {
				continue
			}
			switch {
			case k.UsageCount > best.UsageCount:
				second = best.UsageCount
				best = k
			case k.UsageCount > second:
				second = k.UsageCount
			}
		}
		if best.ID != 0 && best.UsageCount > second {
			main = best.ID
		}
	}

	// Test key: keep a valid current one; else the only key named like a test key; else the
	// only other key nobody has used.
	test := 0
	if testOK && currentTest != main {
		test = currentTest
	} else {
		var named, unused []KeyChoice
		for _, k := range keys {
			if k.ID == main {
				continue
			}
			if isTest(k) {
				named = append(named, k)
			}
			if k.UsageCount == 0 {
				unused = append(unused, k)
			}
		}
		switch {
		case len(named) == 1:
			test = named[0].ID
		case len(named) == 0 && len(unused) == 1:
			test = unused[0].ID
		}
	}

	// A test key was identified but the daily key was not: with exactly two keys the other
	// one is the daily key.
	if main == 0 && test != 0 && len(keys) == 2 {
		for _, k := range keys {
			if k.ID != test {
				main = k.ID
			}
		}
	}

	setup.MainKeyID, setup.TestKeyID = main, test
	setup.Confident = main != 0 && test != 0
	if setup.Confident {
		setup.Message = "已根据名称和使用记录帮你选好了，确认没问题就点「完成」。"
	} else {
		setup.Message = "没能自动判断哪个是你日常使用的 Key，请手动选择。测试 Key 要选一个平时不用的。"
	}
	return setup
}

// SelectKeys stores the chosen main and test keys after checking them against the live key
// list, so a stale or mistyped choice can never be saved.
func (c *Client) SelectKeys(ctx context.Context, mainID, testID int) error {
	if mainID <= 0 || testID <= 0 {
		return errors.New("请同时选择「日常使用的 Key」和「专用测试 Key」")
	}
	if mainID == testID {
		return errors.New("日常使用的 Key 和测试 Key 不能是同一个：检测时会反复切换测试 Key 的分组，会影响你日常使用的 Key")
	}
	raw, err := c.fetchRawKeys(ctx)
	if err != nil {
		return err
	}
	found := map[int]bool{}
	for _, k := range raw {
		found[k.ID] = true
	}
	if !found[mainID] || !found[testID] {
		return fmt.Errorf("选择的 Key 已不存在，请点「重新读取」后再选")
	}
	return c.UpdateSettings(SettingsPayload{MainKeyID: mainID, TestKeyID: testID})
}
