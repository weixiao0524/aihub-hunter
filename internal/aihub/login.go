package aihub

import (
	"encoding/json"
	"regexp"
)

// tokenShape is what a real token looks like; anything else found in page storage is ignored.
var tokenShape = regexp.MustCompile(`^[\w.\-~+/=]{16,}$`)

// TokenProbeScript returns JavaScript that reads the sign-in out of the website's page storage.
// It is run in the login window only, and does nothing unless the page really is one of the
// given site origins, so a redirect to a third-party sign-in page (Linux.do and the like) can
// never be read.
func TokenProbeScript(origins []string) string {
	allowed, _ := json.Marshal(origins)
	return `const allowed = ` + string(allowed) + `;
if (!allowed.includes(location.origin)) return null;
const read = (k) => {
  try {
    let v = localStorage.getItem(k);
    if (!v) return "";
    if (v[0] === '"') { try { v = JSON.parse(v); } catch (e) {} }
    return typeof v === "string" ? v : "";
  } catch (e) { return ""; }
};
let refresh = read("refresh_token");
if (!refresh) {
  for (let i = 0; i < localStorage.length; i++) {
    const k = localStorage.key(i) || "";
    if (/refresh.*token|token.*refresh/i.test(k)) { refresh = read(k); if (refresh) break; }
  }
}
const access = read("auth_token") || read("access_token");
return { refresh: refresh, hasAccess: !!access };`
}

// TokenProbe is what TokenProbeScript reports back.
type TokenProbe struct {
	// OnSite is false while the window shows a page that is not the website itself.
	OnSite bool
	// Refresh is the refresh token, when the website holds one that looks genuine.
	Refresh string
	// SignedIn is true when the website holds some sign-in, even if no refresh token was found.
	SignedIn bool
}

// ParseTokenProbe reads the value Page.Eval returned for TokenProbeScript.
func ParseTokenProbe(v any) TokenProbe {
	m, ok := v.(map[string]any)
	if !ok {
		return TokenProbe{}
	}
	out := TokenProbe{OnSite: true}
	if r, ok := m["refresh"].(string); ok && tokenShape.MatchString(r) {
		out.Refresh = r
	}
	if a, ok := m["hasAccess"].(bool); ok {
		out.SignedIn = a
	}
	out.SignedIn = out.SignedIn || out.Refresh != ""
	return out
}
