package aihub

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func key(id int, name string, usage int) KeyChoice {
	return KeyChoice{ID: id, Name: name, UsageCount: usage, LooksLikeTest: testNamePattern.MatchString(name)}
}

func TestSuggestKeys(t *testing.T) {
	tests := []struct {
		name         string
		keys         []KeyChoice
		curMain      int
		curTest      int
		wantMain     int
		wantTest     int
		wantConfid   bool
		wantNeedMore bool
	}{
		{name: "no keys", keys: nil, wantNeedMore: true},
		{name: "single key cannot be a test key", keys: []KeyChoice{key(1, "cursor", 30)}, wantMain: 1, wantNeedMore: true},
		{
			name:     "two keys: used one is main, unused one is test",
			keys:     []KeyChoice{key(1, "cursor", 30), key(2, "key-2", 0)},
			wantMain: 1, wantTest: 2, wantConfid: true,
		},
		{
			name:     "named test key wins even when both are used",
			keys:     []KeyChoice{key(1, "claude-code", 30), key(2, "my-test", 5)},
			wantMain: 1, wantTest: 2, wantConfid: true,
		},
		{
			name:     "chinese test name",
			keys:     []KeyChoice{key(1, "日常", 12), key(2, "测试专用", 0)},
			wantMain: 1, wantTest: 2, wantConfid: true,
		},
		{
			// Two keys in daily use and nothing says which is for testing: never guess a test key.
			// The busier key is only a pre-selection for the daily key; the user still confirms.
			name:     "both used and unnamed: never guess a test key",
			keys:     []KeyChoice{key(1, "a", 30), key(2, "b", 20)},
			wantMain: 1,
		},
		{
			name: "both equally used: guess neither",
			keys: []KeyChoice{key(1, "a", 30), key(2, "b", 30)},
		},
		{
			name:     "several unused keys: do not guess a test key",
			keys:     []KeyChoice{key(1, "main", 30), key(2, "x", 0), key(3, "y", 0)},
			wantMain: 1,
		},
		{
			// A key whose usage could not be read (-1) is unknown, not unused.
			name:     "unknown usage is not treated as unused",
			keys:     []KeyChoice{key(1, "main", 30), key(2, "mystery", -1)},
			wantMain: 1,
		},
		{
			name:    "keeps a valid existing choice",
			keys:    []KeyChoice{key(1, "a", 30), key(2, "b", 20), key(3, "c", 0)},
			curMain: 2, curTest: 3, wantMain: 2, wantTest: 3, wantConfid: true,
		},
		{
			name:    "existing choice pointing at a deleted key is re-suggested",
			keys:    []KeyChoice{key(1, "cursor", 30), key(2, "key-2", 0)},
			curMain: 97787, curTest: 261522, wantMain: 1, wantTest: 2, wantConfid: true,
		},
		{
			name:    "existing main and test being the same key is not kept",
			keys:    []KeyChoice{key(1, "cursor", 30), key(2, "key-2", 0)},
			curMain: 1, curTest: 1, wantMain: 1, wantTest: 2, wantConfid: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := SuggestKeys(tc.keys, tc.curMain, tc.curTest)
			if got.MainKeyID != tc.wantMain || got.TestKeyID != tc.wantTest {
				t.Errorf("main/test = %d/%d, want %d/%d (%s)", got.MainKeyID, got.TestKeyID, tc.wantMain, tc.wantTest, got.Message)
			}
			if got.Confident != tc.wantConfid {
				t.Errorf("confident = %v, want %v", got.Confident, tc.wantConfid)
			}
			if got.NeedMoreKeys != tc.wantNeedMore {
				t.Errorf("needMoreKeys = %v, want %v", got.NeedMoreKeys, tc.wantNeedMore)
			}
			if got.MainKeyID != 0 && got.MainKeyID == got.TestKeyID {
				t.Errorf("main and test must never be the same key (%d)", got.MainKeyID)
			}
			if got.Message == "" {
				t.Error("every outcome needs a message the user can read")
			}
		})
	}
}

// fakeSite serves just enough of the AIHub API for the login tests.
func fakeSite(t *testing.T, goodRefresh string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/auth/refresh" {
			http.NotFound(w, r)
			return
		}
		var body struct {
			RefreshToken string `json:"refresh_token"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.RefreshToken != goodRefresh {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":401,"message":"invalid refresh token"}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"access_token":"access-` + goodRefresh + `","refresh_token":"rotated-` + goodRefresh + `","expires_in":3600}}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func clientWithAuth(t *testing.T, cfg *AuthConfig) *Client {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	c := NewClient("")
	if cfg != nil {
		if err := c.saveAuthAtomic(*cfg); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func storedAuth(t *testing.T, c *Client) AuthConfig {
	t.Helper()
	b, err := os.ReadFile(c.authPath)
	if err != nil {
		t.Fatal(err)
	}
	var cfg AuthConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestAdoptRefreshTokenKeepsWorkingLoginWhenRejected(t *testing.T) {
	srv := fakeSite(t, "brand-new-token-1234567890")
	c := clientWithAuth(t, &AuthConfig{BaseURL: srv.URL, RelayURL: srv.URL, RefreshToken: "existing-good-token-0000", MainKeyID: 7, TestKeyID: 8})

	err := c.AdoptRefreshToken(context.Background(), "garbage-token-pasted-by-mistake")
	if !errors.Is(err, ErrNeedLogin) {
		t.Fatalf("a rejected token should read as need-login, got %v", err)
	}
	got := storedAuth(t, c)
	if got.RefreshToken != "existing-good-token-0000" || got.MainKeyID != 7 || got.TestKeyID != 8 {
		t.Fatalf("a rejected token must not touch the stored login, got %+v", got)
	}
}

func TestAdoptRefreshTokenStoresRotatedPair(t *testing.T) {
	srv := fakeSite(t, "brand-new-token-1234567890")
	// A first sign-in: a config that only knows where the site is, with no login yet.
	c := clientWithAuth(t, &AuthConfig{BaseURL: srv.URL, RelayURL: srv.URL})
	if err := c.AdoptRefreshToken(context.Background(), "  brand-new-token-1234567890\n"); err != nil {
		t.Fatal(err)
	}
	got := storedAuth(t, c)
	if got.RefreshToken != "rotated-brand-new-token-1234567890" || !strings.HasPrefix(got.AccessToken, "access-") || got.ExpiresAtMs == 0 {
		t.Fatalf("expected the rotated token pair to be stored, got %+v", got)
	}
	info, err := os.Stat(c.authPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("credentials must stay private, mode = %v", info.Mode().Perm())
	}
}

func TestDashboardStatusNeedsLoginWithoutHardcodedKeys(t *testing.T) {
	c := clientWithAuth(t, nil)
	st := c.GetDashboardStatus(context.Background())
	if st.Connected || !st.NeedLogin {
		t.Fatalf("no credentials file should mean need-login, got %+v", st)
	}
	if st.MainKeyID != 0 || st.TestKeyID != 0 {
		t.Fatalf("there must be no built-in key IDs, got main=%d test=%d", st.MainKeyID, st.TestKeyID)
	}
}

func TestRefreshFailuresAreClassified(t *testing.T) {
	if err := refreshRejected(401, "expired"); !errors.Is(err, ErrNeedLogin) {
		t.Errorf("401 means sign in again, got %v", err)
	}
	for _, status := range []int{429, 500, 502, 503} {
		if err := refreshRejected(status, "later"); errors.Is(err, ErrNeedLogin) {
			t.Errorf("HTTP %d is transient and must not log the user out", status)
		}
	}
}

func TestNoKeysChosenIsReportedNotGuessed(t *testing.T) {
	c := clientWithAuth(t, &AuthConfig{BaseURL: "http://127.0.0.1:1", RefreshToken: "x"})
	if _, _, err := c.GetTestKeySecret(context.Background()); !errors.Is(err, ErrNeedKeys) {
		t.Errorf("scanning without a test key should say keys are needed, got %v", err)
	}
	if _, err := c.SwitchKeyGroup(context.Background(), 0, 501); !errors.Is(err, ErrNeedKeys) {
		t.Errorf("switching without a main key should say keys are needed, got %v", err)
	}
}

func TestSelectKeysRejectsUnsafeChoices(t *testing.T) {
	c := clientWithAuth(t, &AuthConfig{BaseURL: "http://127.0.0.1:1", RefreshToken: "x"})
	for _, pair := range [][2]int{{0, 5}, {5, 0}, {5, 5}} {
		if err := c.SelectKeys(context.Background(), pair[0], pair[1]); err == nil {
			t.Errorf("SelectKeys(%d,%d) should be rejected before any request is made", pair[0], pair[1])
		}
	}
	// Nothing may have been written by the rejected calls.
	if _, err := os.Stat(filepath.Join(filepath.Dir(c.authPath), "auth.json")); err == nil {
		if cfg := storedAuth(t, c); cfg.MainKeyID != 0 || cfg.TestKeyID != 0 {
			t.Errorf("rejected choices were saved: %+v", cfg)
		}
	}
}

func TestParseTokenProbe(t *testing.T) {
	if got := ParseTokenProbe(nil); got.OnSite {
		t.Errorf("a page that is not the site must report OnSite=false, got %+v", got)
	}
	got := ParseTokenProbe(map[string]any{"refresh": "abcdefghijklmnop1234", "hasAccess": true})
	if !got.OnSite || got.Refresh != "abcdefghijklmnop1234" || !got.SignedIn {
		t.Errorf("unexpected probe %+v", got)
	}
	// Junk that is not shaped like a token is ignored.
	got = ParseTokenProbe(map[string]any{"refresh": "<html>not a token</html>", "hasAccess": false})
	if got.Refresh != "" || got.SignedIn {
		t.Errorf("junk must not be accepted as a token, got %+v", got)
	}
	// Signed in without a refresh token is reported so the UI can fall back to the manual path.
	got = ParseTokenProbe(map[string]any{"refresh": "", "hasAccess": true})
	if got.Refresh != "" || !got.SignedIn {
		t.Errorf("signed-in-without-refresh not reported, got %+v", got)
	}
}
