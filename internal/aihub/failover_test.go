package aihub

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// deadSite is an address nothing listens on: connecting to it fails.
func deadSite(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	return url
}

func TestOrderBasesPutsTheAnsweringAddressFirst(t *testing.T) {
	c := NewClient("")
	bases := []string{"https://main.example", "https://mirror.example"}

	if got := c.orderBases(bases); !reflect.DeepEqual(got, bases) {
		t.Fatalf("with nothing remembered the configured order stays, got %v", got)
	}
	c.rememberBase("https://mirror.example")
	if got := c.orderBases(bases); !reflect.DeepEqual(got, []string{"https://mirror.example", "https://main.example"}) {
		t.Fatalf("the remembered address should lead, got %v", got)
	}
	if bases[0] != "https://main.example" {
		t.Fatal("orderBases must not reorder the caller's slice")
	}
	c.rememberBase("https://gone.example") // no longer configured: ignored
	if got := c.orderBases(bases); !reflect.DeepEqual(got, bases) {
		t.Fatalf("an address that is not configured must be ignored, got %v", got)
	}
	if got := c.orderBases([]string{"https://only.example"}); len(got) != 1 {
		t.Fatalf("a single address stays as is, got %v", got)
	}
}

func TestRefreshFailsOverToTheMirrorAndRemembersIt(t *testing.T) {
	mirror := fakeSite(t, "good-refresh-token-1234567890")
	c := clientWithAuth(t, &AuthConfig{BaseURL: deadSite(t), RelayURL: mirror.URL})

	start := time.Now()
	if err := c.AdoptRefreshToken(context.Background(), "good-refresh-token-1234567890"); err != nil {
		t.Fatalf("the mirror answers, so signing in should work: %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("failing over took %v", time.Since(start))
	}
	if got := c.orderBases([]string{"https://dead.example", mirror.URL}); got[0] != mirror.URL {
		t.Fatalf("the mirror that answered should now be tried first, got %v", got)
	}
}

func TestUnreachableAddressIsNotRetriedBeforeFailingOver(t *testing.T) {
	c := NewClient("")
	start := time.Now()
	// A GET is normally tried three times with a pause; a refused connection must not be.
	if _, _, err := c.doRawJSON(context.Background(), http.MethodGet, deadSite(t)+"/x", "", nil); err == nil {
		t.Fatal("want an error")
	} else if !isDialError(err) {
		t.Fatalf("expected a dial error, got %v", err)
	}
	if d := time.Since(start); d > 700*time.Millisecond {
		t.Fatalf("retried an unreachable address (took %v)", d)
	}
}

func TestServerErrorsAreStillRetried(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		hj, _ := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		conn.Close() // drop the connection after it was made: a transient failure, not a dial failure
	}))
	defer srv.Close()
	c := NewClient("")
	if _, _, err := c.doRawJSON(context.Background(), http.MethodGet, srv.URL+"/x", "", nil); err == nil {
		t.Fatal("want an error")
	}
	if calls != 3 {
		t.Fatalf("a dropped connection should still be retried 3 times, got %d", calls)
	}
}

func TestRefreshExplainsWhenOnlyTheMirrorAnswersButCannotRefresh(t *testing.T) {
	// The mirror drops sign-in requests (as aihub.dog does) and the main address is unreachable.
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj, _ := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		conn.Close()
	}))
	defer mirror.Close()
	dead := deadSite(t)
	c := clientWithAuth(t, &AuthConfig{BaseURL: dead, RelayURL: mirror.URL, RefreshToken: "some-refresh-token-1234567890"})

	err := c.AdoptRefreshToken(context.Background(), "some-refresh-token-1234567890")
	if err == nil {
		t.Fatal("want an error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "刷新登录只能访问它") || !strings.Contains(msg, dead) || !strings.Contains(msg, "代理或 VPN") {
		t.Fatalf("the error should say what is wrong and what to do, got: %v", err)
	}
	if errors.Is(err, ErrNeedLogin) {
		t.Fatal("an unreachable site is not a rejected login")
	}
}
