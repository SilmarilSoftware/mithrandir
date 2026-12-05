package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// Role is a user's role in Mithrandir (not on the Plex server).
type Role string

// Roles.
const (
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

// User is a person who can sign in.
type User struct {
	ID, PlexUUID, Username, DisplayName string
	Email, AvatarURL                    string
	Role                                Role
	Disabled                            bool
	CreatedAt, UpdatedAt                time.Time
	// LastLoginAt is zero if the user has never signed in.
	LastLoginAt time.Time
}

// NewUser is the input to CreateUser.
type NewUser struct {
	PlexUUID, Username, DisplayName, Email, AvatarURL string
	Role                                              Role
}

// PlexCredential is a user's sealed plex.tv account token.
type PlexCredential struct {
	AccountTokenSealed []byte
	VerifiedAt         time.Time
}

// Session is a signed-in browser session. Only the token's hash is stored.
type Session struct {
	ID, UserID                                   string
	TokenHash, CSRFSealed                        []byte
	LastSeenAt, IdleExpiresAt, AbsoluteExpiresAt time.Time
	Revoked                                      bool
}

// NewSession is the input to Tenant.CreateSession. ID may be set by a caller
// that needs it first, such as to seal a value bound to the row; empty means
// the store generates one.
type NewSession struct {
	ID                               string
	TokenHash, CSRFSealed            []byte
	IdleExpiresAt, AbsoluteExpiresAt time.Time
}

// Invitation lets a person sign in for the first time. Kind is "setup" (the
// first admin, no creator) or "member" (created by an admin).
type Invitation struct {
	ID, Kind, CreatedByUserID string
	CapabilityHash            []byte
	GrantedRole               Role
	ExpiresAt                 time.Time
	Consumed, Revoked         bool
}

// AuthFlow is a Plex PIN sign-in in progress, before any user is known.
type AuthFlow struct {
	ID, Kind, InvitationID, ReturnPath string
	StateHash, PlexPinCodeSealed       []byte
	PlexPinID                          int64
	ExpiresAt                          time.Time
}

// CreateUser adds an active user.
func (s *Store) CreateUser(ctx context.Context, u NewUser) (User, error) {
	row, err := s.q.CreateUser(ctx, db.CreateUserParams{
		ID: s.newID(), PlexUuid: u.PlexUUID, Username: u.Username, DisplayName: u.DisplayName,
		Email: nullString(u.Email), AvatarUrl: nullString(u.AvatarURL), Role: string(u.Role), Now: s.nowMillis(),
	})
	if err != nil {
		return User{}, fmt.Errorf("create user: %w", err)
	}
	return userFromRow(row), nil
}

// UserByPlexUUID finds a user, active or disabled, by their Plex account UUID.
func (s *Store) UserByPlexUUID(ctx context.Context, plexUUID string) (User, error) {
	row, err := s.q.GetUserByPlexUUID(ctx, plexUUID)
	if err != nil {
		return User{}, notFound("user by plex uuid", err)
	}
	return userFromRow(row), nil
}

// DisableUser disables an active user and revokes their sessions. It returns
// ErrNotFound if the user does not exist or is already disabled.
func (s *Store) DisableUser(ctx context.Context, userID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("disable user: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q, now := s.q.WithTx(tx), sql.NullInt64{Int64: s.nowMillis(), Valid: true}
	n, err := q.DisableUser(ctx, db.DisableUserParams{Now: now, ID: userID})
	if err != nil {
		return fmt.Errorf("disable user: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	if err := q.RevokeUserSessions(ctx, db.RevokeUserSessionsParams{Now: now, UserID: userID}); err != nil {
		return fmt.Errorf("revoke sessions: %w", err)
	}
	return tx.Commit()
}

// SessionByTokenHash returns a live session (not revoked, not expired, its
// user active) by the hash of its cookie token.
func (s *Store) SessionByTokenHash(ctx context.Context, tokenHash []byte) (Session, error) {
	row, err := s.q.GetLiveSessionByTokenHash(ctx, db.GetLiveSessionByTokenHashParams{TokenHash: tokenHash, Now: s.nowMillis()})
	if err != nil {
		return Session{}, notFound("session by token", err)
	}
	return sessionFromRow(row), nil
}

// CreateSetupInvitation adds a setup invitation, the kind the setup link
// made before the first admin became the Plex server owner (ADR 0028).
// Only tests use it, to stand for rows older databases still hold.
func (s *Store) CreateSetupInvitation(ctx context.Context, capabilityHash []byte, expiresAt time.Time) (Invitation, error) {
	return s.createInvitation(ctx, "setup", RoleAdmin, "", capabilityHash, expiresAt)
}

// InvitationByCapabilityHash finds an invitation by the hash of its link.
func (s *Store) InvitationByCapabilityHash(ctx context.Context, capabilityHash []byte) (Invitation, error) {
	row, err := s.q.GetInvitationByCapabilityHash(ctx, capabilityHash)
	if err != nil {
		return Invitation{}, notFound("invitation by capability", err)
	}
	return invitationFromRow(row), nil
}

// CreateAuthFlow records a sign-in in progress. f.ID may be set by a caller
// that needs it first, such as to seal a value bound to the row; empty means
// the store generates one.
func (s *Store) CreateAuthFlow(ctx context.Context, f AuthFlow) (AuthFlow, error) {
	id := f.ID
	if id == "" {
		id = s.newID()
	}
	row, err := s.q.CreateAuthFlow(ctx, db.CreateAuthFlowParams{
		ID: id, StateHash: f.StateHash, Kind: f.Kind, InvitationID: nullString(f.InvitationID),
		PlexPinID: f.PlexPinID, PlexPinCodeSealed: f.PlexPinCodeSealed, ReturnPath: f.ReturnPath,
		ExpiresAt: f.ExpiresAt.UnixMilli(), Now: s.nowMillis(),
	})
	if err != nil {
		return AuthFlow{}, fmt.Errorf("create auth flow: %w", err)
	}
	return authFlowFromRow(row), nil
}

// AuthFlowByStateHash returns an unconsumed, unexpired sign-in flow.
func (s *Store) AuthFlowByStateHash(ctx context.Context, stateHash []byte) (AuthFlow, error) {
	row, err := s.q.GetLiveAuthFlowByStateHash(ctx, db.GetLiveAuthFlowByStateHashParams{StateHash: stateHash, Now: s.nowMillis()})
	if err != nil {
		return AuthFlow{}, notFound("auth flow by state", err)
	}
	return authFlowFromRow(row), nil
}

// ConsumeAuthFlow marks a live flow used, so it can finish only once.
func (s *Store) ConsumeAuthFlow(ctx context.Context, id string) error {
	n, err := s.q.ConsumeAuthFlow(ctx, db.ConsumeAuthFlowParams{Now: sql.NullInt64{Int64: s.nowMillis(), Valid: true}, ID: id})
	return rowsOrNotFound("consume auth flow", n, err)
}

// LiveMemberInvitation returns the member invitation for a capability hash
// if it can still be claimed: not consumed, revoked or expired. Otherwise it
// returns ErrNotFound.
func (s *Store) LiveMemberInvitation(ctx context.Context, capabilityHash []byte) (Invitation, error) {
	row, err := s.q.GetLiveMemberInvitation(ctx, db.GetLiveMemberInvitationParams{CapabilityHash: capabilityHash, Now: s.nowMillis()})
	if err != nil {
		return Invitation{}, notFound("live member invitation", err)
	}
	return invitationFromRow(row), nil
}

// ClaimInvitation consumes a live invitation of the given kind by ID and
// creates its claimant with the invitation's role, in one transaction.
// u.Role is ignored. It returns ErrNotFound if the invitation is unknown, of
// another kind, consumed, revoked or expired, or, for a setup invitation, if
// a user already exists. A non-empty address is stored as an instance
// address in the same transaction.
func (s *Store) ClaimInvitation(ctx context.Context, invitationID, kind string, u NewUser, address string) (User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, fmt.Errorf("claim invitation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q, now := s.q.WithTx(tx), s.nowMillis()
	role, err := q.ConsumeInvitation(ctx, db.ConsumeInvitationParams{
		Now: sql.NullInt64{Int64: now, Valid: true}, ID: invitationID, Kind: kind,
	})
	if err != nil {
		return User{}, notFound("consume invitation", err)
	}
	row, err := q.CreateUser(ctx, db.CreateUserParams{
		ID: s.newID(), PlexUuid: u.PlexUUID, Username: u.Username, DisplayName: u.DisplayName,
		Email: nullString(u.Email), AvatarUrl: nullString(u.AvatarURL), Role: role, Now: now,
	})
	if err != nil {
		return User{}, fmt.Errorf("create invited user: %w", err)
	}
	if err := q.SetInvitationClaimedBy(ctx, db.SetInvitationClaimedByParams{UserID: sql.NullString{String: row.ID, Valid: true}, ID: invitationID}); err != nil {
		return User{}, fmt.Errorf("record claimant: %w", err)
	}
	if err := addAddress(ctx, q, address, now); err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, fmt.Errorf("claim invitation: %w", err)
	}
	return userFromRow(row), nil
}

// RecordLogin sets a user's last sign-in time to now.
func (s *Store) RecordLogin(ctx context.Context, userID string) error {
	if err := s.q.RecordUserLogin(ctx, db.RecordUserLoginParams{Now: sql.NullInt64{Int64: s.nowMillis(), Valid: true}, ID: userID}); err != nil {
		return fmt.Errorf("record login: %w", err)
	}
	return nil
}

func (s *Store) createInvitation(ctx context.Context, kind string, role Role, createdBy string, capabilityHash []byte, expiresAt time.Time) (Invitation, error) {
	row, err := s.q.CreateInvitation(ctx, db.CreateInvitationParams{
		ID: s.newID(), CapabilityHash: capabilityHash, Kind: kind, GrantedRole: string(role),
		CreatedByUserID: nullString(createdBy), ExpiresAt: expiresAt.UnixMilli(), Now: s.nowMillis(),
	})
	if err != nil {
		return Invitation{}, fmt.Errorf("create invitation: %w", err)
	}
	return invitationFromRow(row), nil
}

func (s *Store) nowMillis() int64 { return s.now().UnixMilli() }

// newUUID returns a random (version 4) UUID string.
func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never fails
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func notFound(op string, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return fmt.Errorf("%s: %w", op, err)
}

func rowsOrNotFound(op string, n int64, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func nullString(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

func userFromRow(r db.User) User {
	return User{
		ID: r.ID, PlexUUID: r.PlexUuid, Username: r.Username, DisplayName: r.DisplayName,
		Email: r.Email.String, AvatarURL: r.AvatarUrl.String, Role: Role(r.Role), Disabled: r.Status == "disabled",
		CreatedAt: fromMillis(r.CreatedAt), UpdatedAt: fromMillis(r.UpdatedAt),
		LastLoginAt: nullMillis(r.LastLoginAt),
	}
}

func nullMillis(v sql.NullInt64) time.Time {
	if !v.Valid {
		return time.Time{}
	}
	return fromMillis(v.Int64)
}

func sessionFromRow(r db.AuthSession) Session {
	return Session{
		ID: r.ID, UserID: r.UserID, TokenHash: r.TokenHash, CSRFSealed: r.CsrfSealed,
		LastSeenAt: fromMillis(r.LastSeenAt), IdleExpiresAt: fromMillis(r.IdleExpiresAt), AbsoluteExpiresAt: fromMillis(r.AbsoluteExpiresAt), Revoked: r.RevokedAt.Valid,
	}
}

func invitationFromRow(r db.Invitation) Invitation {
	return Invitation{
		ID: r.ID, Kind: r.Kind, CreatedByUserID: r.CreatedByUserID.String, CapabilityHash: r.CapabilityHash,
		GrantedRole: Role(r.GrantedRole), ExpiresAt: fromMillis(r.ExpiresAt), Consumed: r.ConsumedAt.Valid, Revoked: r.RevokedAt.Valid,
	}
}

func authFlowFromRow(r db.AuthFlow) AuthFlow {
	return AuthFlow{
		ID: r.ID, Kind: r.Kind, InvitationID: r.InvitationID.String, ReturnPath: r.ReturnPath,
		StateHash: r.StateHash, PlexPinCodeSealed: r.PlexPinCodeSealed, PlexPinID: r.PlexPinID, ExpiresAt: fromMillis(r.ExpiresAt),
	}
}

// LiveAuthFlowCount counts the sign-ins still waiting for approval: not
// consumed and not expired.
func (s *Store) LiveAuthFlowCount(ctx context.Context) (int64, error) {
	n, err := s.q.CountLiveAuthFlows(ctx, s.nowMillis())
	if err != nil {
		return 0, fmt.Errorf("count live auth flows: %w", err)
	}
	return n, nil
}

// StaleAuthAge is how long an expired, consumed or revoked sign-in, session
// or invitation is kept before PruneAuth deletes it.
const StaleAuthAge = 24 * time.Hour

// PruneAuth deletes the sign-in flows, sessions and invitations that
// expired, were consumed or were revoked more than StaleAuthAge ago, and
// returns how many rows it deleted.
func (s *Store) PruneAuth(ctx context.Context) (int64, error) {
	before := s.now().Add(-StaleAuthAge).UnixMilli()
	var total int64
	err := s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		for _, del := range []struct {
			table string
			run   func(context.Context, int64) (int64, error)
		}{
			// Flows first: a flow cascades away with its invitation anyway.
			{"auth flows", q.DeleteStaleAuthFlows},
			{"sessions", q.DeleteStaleSessions},
			{"invitations", q.DeleteStaleInvitations},
		} {
			n, err := del.run(ctx, before)
			if err != nil {
				return fmt.Errorf("prune %s: %w", del.table, err)
			}
			total += n
		}
		return nil
	})
	return total, err
}
