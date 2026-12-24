package desktop

import (
	"strings"
	"testing"

	"tentacles/internal/desktop/fakemac"
)

func TestSignInAnswersBadToken(t *testing.T) {
	r := newRig(t)
	mac := pretend()
	mac.ClaudeFails = "Failed to authenticate. API Error: 401 authentication_error"
	r.add("office", mac)
	r.start()
	r.mode("office", "working")

	r.wantCode("badtoken", "signIn", m{"mac": "office", "token": "sk-secret-1"})
	if find(r.s.State(), "office").ClaudeSignedIn {
		t.Error("shown as signed in with a refused token")
	}
	r.set("office", func(mac *fakemac.Mac) { mac.ClaudeFails = "API Error: 529 overloaded" })
	r.wantCode("failed", "signIn", m{"mac": "office", "token": "sk-secret-2"})
	if !find(r.s.State(), "office").ClaudeSignedIn {
		t.Error("another failure keeps the token")
	}
	r.set("office", func(mac *fakemac.Mac) { mac.ClaudeFails = "" })
	r.must("signIn", m{"mac": "office", "token": "sk-secret-3"}, nil)
	if n := r.w.Count("ssh", "Reply with the word ok."); n != 3 {
		t.Errorf("Claude Code was tried %d times", n)
	}
	r.do(func() {
		for where, s := range map[string]string{"state": r.states.String(), "log": r.logged.String(), "calls": strings.Join(r.w.Calls(), "\n")} {
			if strings.Contains(s, "sk-secret") {
				t.Error("token in the", where)
			}
		}
	})
}
