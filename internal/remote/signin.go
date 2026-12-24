package remote

// Signing Claude Code in there: the token is stored, tried, and taken back out
// if Claude refuses it. The earlier one stays on that Mac the whole time.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
)

const (
	tokenDir = `"$HOME/.config/tentacles"`
	// ${HOME:?}, because these are written over and deleted.
	liveToken = `"${HOME:?}/.config/tentacles/claude-token"`
	oldToken  = `"${HOME:?}/.config/tentacles/claude-token.old"`
)

// signInLimit is how long Claude Code may take to answer.
var signInLimit = 60 * time.Second

// refusals is what Claude Code says about a token it does not accept.
var refusals = []string{"authentication_error", "failed to authenticate", "invalid api key", "invalid bearer token",
	"invalid authentication credentials", "oauth token has expired", "oauth token revoked", "please run /login"}

// SignIn stores the token for Claude Code there and runs it once, without
// tools, to see that it works. A token Claude refuses is ErrBadToken, and what
// was there before is put back. Any other failure keeps the new one.
func (r Client) SignIn(ctx context.Context, token string) error {
	if token == "" || strings.ContainsFunc(token, unicode.IsSpace) {
		return failure(ErrBadToken, "")
	}
	store := "umask 077; mkdir -p " + tokenDir + " && rm -f " + oldToken +
		" && { [ ! -f " + liveToken + " ] || cp -p " + liveToken + " " + oldToken + "; } && cat > " + liveToken
	if err := r.feed(ctx, store, token); err != nil {
		return err
	}

	limited, cancel := context.WithTimeout(ctx, signInLimit)
	defer cancel()
	out, stderr, err := r.capture(limited, claudeScript(
		[]string{"--tools", "", "--strict-mcp-config", "--", "Reply with the word ok."}))
	var reply struct {
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
	}
	_ = json.Unmarshal([]byte(lastLine(out)), &reply) // not JSON when it failed early

	switch said := strings.ToLower(out + stderr); {
	case err == nil && !reply.IsError:
	case limited.Err() != nil:
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err = failure(ErrNoAnswer, "")
	case has(said, refusals...):
		// Should putting it back fail, the answer is still that it is no good.
		_, _, _ = r.capture(ctx, "if [ -f "+oldToken+" ]; then mv -f "+oldToken+" "+liveToken+"; else rm -f "+liveToken+"; fi")
		return failure(ErrBadToken, "")
	default:
		// What Claude printed may hold the token, so it is taken out.
		detail := reply.Result
		if detail == "" {
			detail = lastLine(stderr)
		}
		detail = strings.ReplaceAll(detail, token, "…")
		var e *Error
		if errors.As(err, &e) {
			e.Detail = detail
		} else if err == nil {
			err = &Error{Detail: detail, text: "Claude Code did not answer: " + detail}
		}
	}
	_, _, _ = r.capture(ctx, "rm -f "+oldToken) // the next sign in removes it too
	return err
}
