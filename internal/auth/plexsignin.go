package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// Sign-in kinds. A login needs an existing user, or on an instance with no
// users yet makes a Plex server owner the first admin; member claims an
// admin's invitation.
const (
	KindLogin  = "login"
	KindMember = "member"
)

// SignInTTL caps how long a sign-in may wait for the person to approve the
// PIN on plex.tv. Plex's own PIN expiry applies if it is sooner.
const SignInTTL = 15 * time.Minute

// PlexAuthURL is where the person approves a PIN.
const PlexAuthURL = "https://app.plex.tv/auth"

// maxReturnTo bounds the stored return path.
const maxReturnTo = 512

var (
	// ErrInvalidInvitation means the invitation link is missing, unknown,
	// used, revoked or expired.
	ErrInvalidInvitation = errors.New("auth: invalid invitation link")
	// ErrInvalidReturnTo means returnTo is not a path on this origin.
	ErrInvalidReturnTo = errors.New("auth: returnTo must be a path on this site")
	// ErrNoSignIn means the sign-in is unknown, expired or already finished,
	// or Plex refused its PIN. The person starts again.
	ErrNoSignIn = errors.New("auth: no sign-in in progress")
	// ErrNotAllowed means the Plex account has no Mithrandir user it may
	// sign in as.
	ErrNotAllowed = errors.New("auth: this Plex account cannot sign in here")
	// ErrNotServerOwner means nobody has set up the instance yet and plex.tv
	// does not report that the Plex account owns a Plex Media Server, so it
	// cannot become the first admin.
	ErrNotServerOwner = errors.New("auth: only a Plex server owner can set up Mithrandir")
	// ErrSetupAddress means nobody has set up the instance yet and the
	// sign-in came from an address the first admin may not claim from: a
	// public name, which a DNS-rebinding page could also use.
	ErrSetupAddress = errors.New("auth: set up Mithrandir from its IP address or home network name")
)

// PlexTokenAD binds a user's sealed plex.tv token to their credential row,
// which is unique per user.
func PlexTokenAD(userID string) seal.AD {
	return seal.AD{Table: "plex_credentials", Column: "account_token_sealed", ID: userID}
}

func pinCodeAD(flowID string) seal.AD {
	return seal.AD{Table: "auth_flows", Column: "plex_pin_code_sealed", ID: flowID}
}

// PlexSignIn runs the Plex PIN flow. Start creates a PIN and an auth_flows
// row whose random state goes only to the browser; Poll checks the PIN
// and, once the person approves it on plex.tv, finishes the sign-in.
type PlexSignIn struct {
	Store    *store.Store
	Sealer   *seal.Sealer
	Sessions *Sessions
	TV       plex.TV
	// Identity names this instance to Plex in the approval URL.
	Identity plex.Identity
	Clock    func() time.Time
	NewID    func() string
	// Random supplies state bytes; crypto/rand.Reader outside tests.
	Random io.Reader
	// AuthURL is where the person approves the PIN. Empty means
	// PlexAuthURL; demo mode points it at the fake Plex sign-in page.
	AuthURL string
	// ClaimFromAnyHost lets the first admin set up the instance from any
	// address, not only one ClaimableHost accepts. Demo mode sets it, and so
	// does a configured public URL, which the origin check already pins.
	ClaimFromAnyHost bool
	// Addresses, if set, is refreshed when claiming the instance stores its
	// first address.
	Addresses *Addresses
}

// SignInRequest starts a sign-in. Capability is the invitation link's
// capability, required for a member sign-in.
type SignInRequest struct {
	Kind, Capability, ReturnTo string
}

// PendingSignIn is a started sign-in. State goes in a cookie and is never
// stored; the person approves the PIN at AuthURL.
type PendingSignIn struct {
	State     string
	AuthURL   string
	ExpiresAt time.Time
}

// SignedIn is a finished sign-in.
type SignedIn struct {
	Session  Started
	ReturnTo string
}

// Start validates the request, creates a plex.tv PIN and records the flow.
func (p *PlexSignIn) Start(ctx context.Context, r SignInRequest) (PendingSignIn, error) {
	returnTo, err := ValidReturnTo(r.ReturnTo)
	if err != nil {
		return PendingSignIn{}, err
	}
	var invitationID string
	switch r.Kind {
	case KindLogin:
	case KindMember:
		inv, err := p.liveInvitation(ctx, r.Capability)
		if err != nil {
			return PendingSignIn{}, err
		}
		invitationID = inv.ID
	default:
		return PendingSignIn{}, fmt.Errorf("auth: unknown sign-in kind %q", r.Kind)
	}
	pin, err := p.TV.CreatePIN(ctx)
	if err != nil {
		return PendingSignIn{}, err
	}
	state, err := randomToken(p.Random)
	if err != nil {
		return PendingSignIn{}, err
	}
	id := p.NewID()
	code, err := p.Sealer.Seal([]byte(pin.Code), pinCodeAD(id))
	if err != nil {
		return PendingSignIn{}, fmt.Errorf("seal PIN code: %w", err)
	}
	ttl := SignInTTL
	if pin.ExpiresIn > 0 && pin.ExpiresIn < ttl {
		ttl = pin.ExpiresIn
	}
	flow, err := p.Store.CreateAuthFlow(ctx, store.AuthFlow{
		ID: id, Kind: r.Kind, InvitationID: invitationID, ReturnPath: returnTo,
		StateHash: hashToken(state), PlexPinCodeSealed: code, PlexPinID: pin.ID,
		ExpiresAt: p.Clock().Add(ttl),
	})
	if err != nil {
		return PendingSignIn{}, err
	}
	q := url.Values{
		"clientID":                 {p.Identity.ClientIdentifier},
		"code":                     {pin.Code},
		"context[device][product]": {p.Identity.Product},
	}
	authURL := p.AuthURL
	if authURL == "" {
		authURL = PlexAuthURL
	}
	return PendingSignIn{State: state, AuthURL: authURL + "#?" + q.Encode(), ExpiresAt: flow.ExpiresAt}, nil
}

func (p *PlexSignIn) liveInvitation(ctx context.Context, capability string) (store.Invitation, error) {
	if capability == "" {
		return store.Invitation{}, ErrInvalidInvitation
	}
	inv, err := p.Store.LiveMemberInvitation(ctx, HashCapability(capability))
	if errors.Is(err, store.ErrNotFound) {
		return store.Invitation{}, ErrInvalidInvitation
	}
	return inv, err
}

// Poll checks the sign-in behind state. It returns (nil, nil) while the
// person has not approved the PIN yet. Once they have, it consumes the
// flow, creates or matches the user, stores their sealed Plex token and
// starts a session. origin is the request's Origin header, which passed the
// origin check: claiming the instance stores it as the first address.
func (p *PlexSignIn) Poll(ctx context.Context, state, origin string) (*SignedIn, error) {
	if state == "" {
		return nil, ErrNoSignIn
	}
	flow, err := p.Store.AuthFlowByStateHash(ctx, hashToken(state))
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrNoSignIn
	}
	if err != nil {
		return nil, err
	}
	code, err := p.Sealer.Open(flow.PlexPinCodeSealed, pinCodeAD(flow.ID))
	if errors.Is(err, seal.ErrOpen) {
		return nil, ErrNoSignIn
	}
	if err != nil {
		return nil, fmt.Errorf("open PIN code: %w", err)
	}
	pin, err := p.TV.CheckPIN(ctx, flow.PlexPinID, string(code))
	var se *plex.StatusError
	if errors.As(err, &se) && (se.Code == http.StatusNotFound || se.Code == http.StatusUnauthorized) {
		// Plex refused or forgot the PIN: this flow can never finish.
		_ = p.Store.ConsumeAuthFlow(ctx, flow.ID)
		return nil, ErrNoSignIn
	}
	if err != nil {
		return nil, err
	}
	if pin.AuthToken == "" {
		return nil, nil
	}
	if err := p.Store.ConsumeAuthFlow(ctx, flow.ID); errors.Is(err, store.ErrNotFound) {
		return nil, ErrNoSignIn // another poll finished it first
	} else if err != nil {
		return nil, err
	}
	account, err := p.TV.User(ctx, pin.AuthToken)
	if err != nil {
		return nil, err
	}
	if account.UUID == "" {
		return nil, errors.New("auth: plex.tv returned an account without a UUID")
	}
	user, err := p.matchUser(ctx, flow, account, pin.AuthToken, Origin(origin))
	if err != nil {
		return nil, err
	}
	t, err := p.Store.Tenant(ctx, user.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrNotAllowed
	}
	if err != nil {
		return nil, err
	}
	sealed, err := p.Sealer.Seal([]byte(pin.AuthToken), PlexTokenAD(user.ID))
	if err != nil {
		return nil, fmt.Errorf("seal plex token: %w", err)
	}
	if err := t.SavePlexCredential(ctx, store.PlexCredential{AccountTokenSealed: sealed, VerifiedAt: p.Clock()}); err != nil {
		return nil, err
	}
	if err := p.Store.RecordLogin(ctx, user.ID); err != nil {
		return nil, err
	}
	started, err := p.Sessions.Start(ctx, t)
	if err != nil {
		return nil, err
	}
	return &SignedIn{Session: started, ReturnTo: flow.ReturnPath}, nil
}

// matchUser finds the account's user, or creates one: for a member flow by
// claiming the invitation, and for a login on an instance with no users yet
// as the first admin. A person who already has a user signs in as that user
// and leaves the invitation unused.
func (p *PlexSignIn) matchUser(ctx context.Context, flow store.AuthFlow, a plex.User, token, origin string) (store.User, error) {
	user, err := p.Store.UserByPlexUUID(ctx, a.UUID)
	switch {
	case err == nil:
		if user.Disabled {
			return store.User{}, ErrNotAllowed
		}
		return user, nil
	case !errors.Is(err, store.ErrNotFound):
		return store.User{}, err
	case flow.Kind == KindLogin:
		return p.firstAdmin(ctx, a, token, origin)
	}
	user, err = p.Store.ClaimInvitation(ctx, flow.InvitationID, flow.Kind, newUser(a), "")
	if errors.Is(err, store.ErrNotFound) {
		return store.User{}, ErrInvalidInvitation
	}
	return user, err
}

func (p *PlexSignIn) refreshAddresses(ctx context.Context, added string) error {
	if added == "" {
		return nil
	}
	if err := p.Addresses.Refresh(ctx); err != nil {
		return fmt.Errorf("refresh addresses: %w", err)
	}
	return nil
}

// SetupStatus reports whether anyone has set up the instance yet, and if
// not, whether a page whose request has this Host may set it up.
func (p *PlexSignIn) SetupStatus(ctx context.Context, host string) (claimed, claimableHere bool, err error) {
	claimed, err = p.Store.HasUsers(ctx)
	if err != nil {
		return false, false, err
	}
	return claimed, !claimed && (p.ClaimFromAnyHost || ClaimableHost(host)), nil
}

// firstAdmin makes the account the first admin, and origin the instance's
// first address, when nobody has set up the instance yet and plex.tv reports
// that the account owns a Plex Media Server (ADR 0028). Once anyone holds
// it, a person needs an invitation like everyone else.
func (p *PlexSignIn) firstAdmin(ctx context.Context, a plex.User, token, origin string) (store.User, error) {
	has, err := p.Store.HasUsers(ctx)
	if err != nil {
		return store.User{}, err
	}
	if has {
		return store.User{}, ErrNotAllowed
	}
	if !p.ClaimFromAnyHost && !ClaimableOrigin(origin) {
		return store.User{}, ErrSetupAddress
	}
	servers, err := p.TV.Resources(ctx, token)
	if err != nil {
		return store.User{}, fmt.Errorf("list the account's servers: %w", err)
	}
	if !slices.ContainsFunc(servers, func(s plex.Server) bool { return s.Owned }) {
		return store.User{}, ErrNotServerOwner
	}
	user, err := p.Store.CreateFirstAdmin(ctx, newUser(a), origin)
	if errors.Is(err, store.ErrNotFound) {
		return store.User{}, ErrNotAllowed // another sign-in made the first admin
	}
	if err != nil {
		return store.User{}, err
	}
	return user, p.refreshAddresses(ctx, origin)
}

// newUser is the Mithrandir user for a Plex account.
func newUser(a plex.User) store.NewUser {
	display := a.Title
	if display == "" {
		display = a.Username
	}
	return store.NewUser{PlexUUID: a.UUID, Username: a.Username, DisplayName: display, Email: a.Email, AvatarURL: a.Thumb}
}

// ValidReturnTo returns returnTo if it is a path on this origin, "/" if it
// is empty, and ErrInvalidReturnTo otherwise. It refuses absolute and
// scheme-relative URLs, backslashes and control characters, which browsers
// may read as another origin.
func ValidReturnTo(returnTo string) (string, error) {
	if returnTo == "" {
		return "/", nil
	}
	if len(returnTo) > maxReturnTo || !strings.HasPrefix(returnTo, "/") || strings.HasPrefix(returnTo, "//") ||
		strings.ContainsFunc(returnTo, func(r rune) bool { return r == '\\' || r < 0x20 || r == 0x7f }) {
		return "", ErrInvalidReturnTo
	}
	u, err := url.Parse(returnTo)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return "", ErrInvalidReturnTo
	}
	return returnTo, nil
}
