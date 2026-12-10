package ai

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/openai/openai-go"
	"google.golang.org/genai"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// FailureKind sorts a failed call to a model host by what the admin can do
// about it.
type FailureKind string

// The kinds of failure, as the API reports them.
const (
	FailureAuth        FailureKind = "auth"        // the host rejected the key (401, 403)
	FailureUnreachable FailureKind = "unreachable" // no answer: DNS, refused, timeout, a blocked address
	FailureModel       FailureKind = "model"       // the host has no such model (404)
	FailureCap         FailureKind = "cap"         // the provider's monthly token cap is reached
	FailureUnsupported FailureKind = "unsupported" // the model answered but could not do the job
	FailureOther       FailureKind = "other"
)

// Failure is a failed call explained for a person: its kind and one short
// sentence. The raw error, with its request IDs and response body, belongs
// in the log only.
type Failure struct {
	Kind    FailureKind
	Message string
}

// StatusError is a host's answer other than 200.
type StatusError struct{ Code int }

func (e *StatusError) Error() string {
	return fmt.Sprintf("the host answered %d %s", e.Code, http.StatusText(e.Code))
}

// ollamaStatus finds the status the Ollama plugin writes only into its
// messages, such as "server returned non-200 status: 401, body: …".
var ollamaStatus = regexp.MustCompile(`\bstatus:? (\d{3})\b`)

// statusOf returns the HTTP status a failed call got from its host, or 0
// when it got no answer.
func statusOf(err error) int {
	var se *StatusError
	var ae *anthropic.Error
	var oe *openai.Error
	var ge genai.APIError
	switch {
	case errors.As(err, &se):
		return se.Code
	case errors.As(err, &ae):
		return ae.StatusCode
	case errors.As(err, &oe):
		return oe.StatusCode
	case errors.As(err, &ge):
		return geminiStatus(ge)
	}
	if m := ollamaStatus.FindStringSubmatch(err.Error()); m != nil {
		code, _ := strconv.Atoi(m[1])
		return code
	}
	return 0
}

// geminiStatus is the status of a Gemini API error. Gemini answers a key it
// does not know with 400 and the reason API_KEY_INVALID, which is a
// rejected key like any other host's 401.
func geminiStatus(e genai.APIError) int {
	for _, d := range e.Details {
		if d["reason"] == "API_KEY_INVALID" {
			return http.StatusUnauthorized
		}
	}
	return e.Code
}

// Classify sorts a failed call to a model host.
func Classify(err error) FailureKind {
	if errors.Is(err, ErrTokenCap) {
		return FailureCap
	}
	if errors.Is(err, ErrInvalidOutput) {
		return FailureUnsupported
	}
	switch code := statusOf(err); {
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return FailureAuth
	case code == http.StatusNotFound:
		return FailureModel
	case code != 0:
		return FailureOther
	}
	var dns *net.DNSError
	var op *net.OpError
	var ne net.Error
	if errors.Is(err, ErrBlockedAddress) || errors.Is(err, ErrRedirect) || errors.Is(err, context.DeadlineExceeded) ||
		errors.As(err, &dns) || errors.As(err, &op) || (errors.As(err, &ne) && ne.Timeout()) {
		return FailureUnreachable
	}
	return FailureOther
}

// Explain turns a call to model on p that failed with err into one short,
// actionable sentence. Setup and Settings › AI models both show it.
func Explain(err error, p store.AIProvider, model string) Failure {
	kind := Classify(err)
	var msg string
	switch kind {
	case FailureAuth:
		msg = fmt.Sprintf("%s rejected the API key. Check it in the provider.", p.Name)
	case FailureModel:
		msg = fmt.Sprintf("%s doesn't have a model called %s.", p.Name, model)
	case FailureCap:
		msg = fmt.Sprintf("%s reached its monthly token cap of %d tokens. Raise it in the provider.", p.Name, p.MonthlyTokenCap)
	case FailureUnsupported:
		msg = fmt.Sprintf("%s answered, but its reply didn't match the JSON schema.", model)
	case FailureUnreachable:
		msg = unreachable(err, p)
	default:
		msg = fmt.Sprintf("The call to %s failed. The server log has the details.", p.Name)
	}
	return Failure{Kind: kind, Message: msg}
}

// ExplainList says why p's model list could not be loaded, such as
// "Couldn't load Anthropic's model list (the key was rejected)."
func ExplainList(err error, p store.AIProvider) Failure {
	kind := Classify(err)
	why := ""
	switch kind {
	case FailureAuth:
		why = " (the key was rejected)"
	case FailureUnreachable:
		if errors.Is(err, ErrBlockedAddress) {
			why = " (its address is a link-local or cloud metadata address)"
		} else {
			why = fmt.Sprintf(" (couldn't reach %s)", hostOf(p))
		}
	default:
		kind = FailureOther
	}
	return Failure{Kind: kind, Message: fmt.Sprintf("Couldn't load %s's model list%s.", p.Name, why)}
}

func unreachable(err error, p store.AIProvider) string {
	if errors.Is(err, ErrBlockedAddress) {
		return fmt.Sprintf("%s is a link-local or cloud metadata address, which can't be a model host.", hostOf(p))
	}
	return fmt.Sprintf("Couldn't reach %s.", hostOf(p))
}

// hostOf names the host p's requests go to.
func hostOf(p store.AIProvider) string {
	if u, err := url.Parse(defaultBaseURL(p)); err == nil && u.Host != "" {
		return u.Host
	}
	return p.Name
}
