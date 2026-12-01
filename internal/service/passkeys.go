package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
)

const (
	challengeTTL          = 5 * time.Minute
	passkeyNameMaxRunes   = 80
	defaultPasskeyName    = "Passkey"
	passkeyRPDisplayName  = "Edition"
	registerChallengeKind = "register"
	loginChallengeKind    = "login"
)

// PasskeyService runs WebAuthn ceremonies against single-use challenges.
type PasskeyService struct {
	db        *db.DB
	auth      *AuthService
	publicURL string
	rpID      string
	rpOrigins []string
	now       func() time.Time
}

// NewPasskeyService builds a PasskeyService. With neither publicURL nor rpID
// set, the relying party follows the request origin.
func NewPasskeyService(d *db.DB, auth *AuthService, publicURL, rpID string, rpOrigins []string) *PasskeyService {
	s := &PasskeyService{db: d, auth: auth, publicURL: normalizeOrigin(publicURL), rpID: strings.TrimSpace(rpID), now: time.Now}
	for _, origin := range rpOrigins {
		if origin = normalizeOrigin(origin); origin != "" {
			s.rpOrigins = append(s.rpOrigins, origin)
		}
	}
	return s
}

// WithClock replaces the service clock, for challenge-expiry tests.
func (s *PasskeyService) WithClock(now func() time.Time) *PasskeyService {
	if now != nil {
		s.now = now
	}
	return s
}

// PasskeysEnabledForOrigin reports whether a ceremony may start for the origin.
func (s *PasskeyService) PasskeysEnabledForOrigin(requestOrigin string) bool {
	if _, err := s.buildWebAuthn(requestOrigin); err != nil {
		return false
	}
	origin := normalizeOrigin(requestOrigin)
	if configuredOrigins := s.effectiveOrigins(); len(configuredOrigins) > 0 {
		for _, configured := range configuredOrigins {
			if sameOrigin(configured, origin) {
				return true
			}
		}
		return false
	}
	return validPasskeyOrigin(origin)
}

// BeginRegistration starts a registration ceremony, excluding owned credentials.
func (s *PasskeyService) BeginRegistration(ctx context.Context, userID int64, requestOrigin string) (string, *protocol.CredentialCreation, error) {
	wa, err := s.buildWebAuthn(requestOrigin)
	if err != nil {
		return "", nil, err
	}
	if err := s.pruneChallenges(ctx); err != nil {
		return "", nil, err
	}
	waUser, err := s.waUserFor(ctx, userID)
	if err != nil {
		return "", nil, err
	}
	exclusions := make([]protocol.CredentialDescriptor, len(waUser.credentials))
	for i := range waUser.credentials {
		exclusions[i] = waUser.credentials[i].Descriptor()
	}
	creation, session, err := wa.BeginRegistration(waUser,
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{UserVerification: protocol.VerificationPreferred}),
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementPreferred),
		webauthn.WithExclusions(exclusions))
	if err != nil {
		return "", nil, err
	}
	challengeID, err := s.storeChallenge(ctx, registerChallengeKind, &userID, session)
	return challengeID, creation, err
}

// FinishRegistration verifies the attestation and stores the passkey.
func (s *PasskeyService) FinishRegistration(ctx context.Context, userID int64, challengeID, name, requestOrigin string, credentialJSON []byte) (model.Passkey, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = defaultPasskeyName
	}
	if utf8.RuneCountInString(name) > passkeyNameMaxRunes {
		return model.Passkey{}, ErrInvalidInput
	}
	if err := s.pruneChallenges(ctx); err != nil {
		return model.Passkey{}, err
	}
	session, owner, err := s.consumeChallenge(ctx, challengeID, registerChallengeKind)
	if err != nil {
		return model.Passkey{}, err
	}
	if owner == nil || *owner != userID {
		return model.Passkey{}, ErrUnauthorized
	}
	wa, err := s.buildWebAuthn(requestOrigin)
	if err != nil {
		return model.Passkey{}, err
	}
	waUser, err := s.waUserFor(ctx, userID)
	if err != nil {
		return model.Passkey{}, err
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(credentialJSON)
	if err != nil {
		return model.Passkey{}, ErrInvalidInput
	}
	credential, err := wa.CreateCredential(waUser, *session, parsed)
	if err != nil {
		return model.Passkey{}, ErrInvalidInput
	}
	transports, err := json.Marshal(credential.Transport)
	if err != nil {
		return model.Passkey{}, err
	}
	var passkey model.Passkey
	err = s.db.WriteQueryRow(ctx, `
		INSERT INTO passkeys
			(user_id, name, credential_id, public_key, attestation_type, aaguid,
			 sign_count, transports_json, backup_eligible, backup_state)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id, user_id, name, backup_eligible, backup_state, created_at`,
		userID, name, credential.ID, credential.PublicKey, credential.AttestationType,
		credential.Authenticator.AAGUID, int64(credential.Authenticator.SignCount), string(transports),
		credential.Flags.BackupEligible, credential.Flags.BackupState).
		Scan(&passkey.ID, &passkey.UserID, &passkey.Name, &passkey.BackupEligible, &passkey.BackupState, db.ScanTime(&passkey.CreatedAt))
	if err != nil {
		if db.IsUniqueViolation(err) {
			return model.Passkey{}, ErrConflict
		}
		return model.Passkey{}, err
	}
	return passkey, nil
}

// BeginLogin starts a login ceremony. An empty username is discoverable.
func (s *PasskeyService) BeginLogin(ctx context.Context, username, requestOrigin string) (string, *protocol.CredentialAssertion, error) {
	wa, err := s.buildWebAuthn(requestOrigin)
	if err != nil {
		return "", nil, err
	}
	if err := s.pruneChallenges(ctx); err != nil {
		return "", nil, err
	}
	var (
		assertion *protocol.CredentialAssertion
		session   *webauthn.SessionData
		owner     *int64
	)
	if normalizeUsername(username) == "" {
		assertion, session, err = wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationPreferred))
	} else {
		var user *model.User
		var waUser *webauthnUser
		user, err = s.auth.GetUserByUsername(ctx, username)
		if err == nil {
			waUser, err = s.waUserFor(ctx, user.ID)
		}
		if err == nil && len(waUser.credentials) == 0 {
			err = ErrNotFound
		}
		if err == nil {
			assertion, session, err = wa.BeginLogin(waUser, webauthn.WithUserVerification(protocol.VerificationPreferred))
		}
		if err == nil {
			owner = &user.ID
		}
	}
	if err != nil {
		return "", nil, err
	}
	challengeID, err := s.storeChallenge(ctx, loginChallengeKind, owner, session)
	return challengeID, assertion, err
}

// FinishLogin verifies an assertion and returns the authenticated user.
func (s *PasskeyService) FinishLogin(ctx context.Context, challengeID, requestOrigin string, credentialJSON []byte) (*model.User, error) {
	if err := s.pruneChallenges(ctx); err != nil {
		return nil, err
	}
	session, _, err := s.consumeChallenge(ctx, challengeID, loginChallengeKind)
	if err != nil {
		return nil, err
	}
	wa, err := s.buildWebAuthn(requestOrigin)
	if err != nil {
		return nil, err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(credentialJSON)
	if err != nil {
		return nil, ErrInvalidInput
	}
	var (
		credential *webauthn.Credential
		user       *model.User
	)
	if len(session.UserID) == 0 {
		credential, err = wa.ValidateDiscoverableLogin(func(rawID, userHandle []byte) (webauthn.User, error) {
			return s.discoverableUser(ctx, rawID, userHandle)
		}, *session, parsed)
		if err == nil {
			var userID int64
			if err = s.db.QueryRow(ctx, `SELECT user_id FROM passkeys WHERE credential_id = ?`, credential.ID).Scan(&userID); err == nil {
				user, err = s.auth.GetUserByID(ctx, userID)
			}
		}
	} else {
		var userID int64
		if len(session.UserID) == 8 {
			userID = int64(binary.BigEndian.Uint64(session.UserID))
		}
		user, err = s.auth.GetUserByID(ctx, userID)
		var waUser *webauthnUser
		if err == nil {
			waUser, err = s.waUserFor(ctx, userID)
		}
		if err == nil {
			credential, err = wa.ValidateLogin(waUser, *session, parsed)
		}
	}
	if err != nil || credential.Authenticator.CloneWarning {
		return nil, ErrUnauthorized
	}
	result, err := s.db.Exec(ctx, `
		UPDATE passkeys SET sign_count = ?, backup_eligible = ?, backup_state = ?, last_used_at = ?
		WHERE credential_id = ?`, int64(credential.Authenticator.SignCount),
		credential.Flags.BackupEligible, credential.Flags.BackupState, db.FormatTime(s.now()), credential.ID)
	if err != nil {
		return nil, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected != 1 {
		// The credential was deleted after the assertion was validated.
		return nil, ErrUnauthorized
	}
	return s.auth.GetUserByID(ctx, user.ID)
}

// ListPasskeys returns the user's passkeys without key material.
func (s *PasskeyService) ListPasskeys(ctx context.Context, userID int64) ([]model.Passkey, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, user_id, name, backup_eligible, backup_state, created_at, last_used_at
		FROM passkeys WHERE user_id = ? ORDER BY created_at DESC, id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	passkeys := make([]model.Passkey, 0)
	for rows.Next() {
		var passkey model.Passkey
		if err := rows.Scan(&passkey.ID, &passkey.UserID, &passkey.Name, &passkey.BackupEligible,
			&passkey.BackupState, db.ScanTime(&passkey.CreatedAt), db.ScanNullTime(&passkey.LastUsedAt)); err != nil {
			return nil, err
		}
		passkeys = append(passkeys, passkey)
	}
	return passkeys, rows.Err()
}

// DeletePasskey removes one of the user's passkeys, or returns ErrNotFound.
func (s *PasskeyService) DeletePasskey(ctx context.Context, userID, passkeyID int64) error {
	result, err := s.db.Exec(ctx, `DELETE FROM passkeys WHERE id = ? AND user_id = ?`, passkeyID, userID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// webauthnUser adapts a user and its stored credentials to webauthn.User.
type webauthnUser struct {
	user        model.User
	credentials []webauthn.Credential
}

func (u *webauthnUser) WebAuthnID() []byte {
	raw := make([]byte, 8)
	binary.BigEndian.PutUint64(raw, uint64(u.user.ID))
	return raw
}

func (u *webauthnUser) WebAuthnName() string { return u.user.Username }

func (u *webauthnUser) WebAuthnDisplayName() string {
	if u.user.DisplayName != "" {
		return u.user.DisplayName
	}
	return u.user.Username
}

func (u *webauthnUser) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

func (s *PasskeyService) waUserFor(ctx context.Context, userID int64) (*webauthnUser, error) {
	user, err := s.auth.GetUserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT credential_id, public_key, attestation_type, aaguid, sign_count,
		       transports_json, backup_eligible, backup_state
		FROM passkeys WHERE user_id = ? ORDER BY created_at DESC, id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var credentials []webauthn.Credential
	for rows.Next() {
		var (
			credentialID, publicKey, aaguid []byte
			attestationType, transportsJSON string
			signCount                       int64
			backupEligible, backupState     bool
		)
		if err := rows.Scan(&credentialID, &publicKey, &attestationType, &aaguid,
			&signCount, &transportsJSON, &backupEligible, &backupState); err != nil {
			return nil, err
		}
		var transports []protocol.AuthenticatorTransport
		if transportsJSON != "" {
			if err := json.Unmarshal([]byte(transportsJSON), &transports); err != nil {
				return nil, err
			}
		}
		var flags protocol.AuthenticatorFlags
		if backupEligible {
			flags |= protocol.FlagBackupEligible
		}
		if backupState {
			flags |= protocol.FlagBackupState
		}
		credentials = append(credentials, webauthn.Credential{
			ID: credentialID, PublicKey: publicKey, AttestationType: attestationType,
			Transport: transports, Flags: webauthn.NewCredentialFlags(flags),
			Authenticator: webauthn.Authenticator{AAGUID: aaguid, SignCount: uint32(signCount)},
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &webauthnUser{user: *user, credentials: credentials}, nil
}

// discoverableUser resolves a user handle, falling back to the credential id.
func (s *PasskeyService) discoverableUser(ctx context.Context, rawID, userHandle []byte) (webauthn.User, error) {
	if len(userHandle) == 8 {
		if user, err := s.waUserFor(ctx, int64(binary.BigEndian.Uint64(userHandle))); err == nil {
			return user, nil
		} else if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}
	var userID int64
	if err := s.db.QueryRow(ctx, `SELECT user_id FROM passkeys WHERE credential_id = ?`, rawID).Scan(&userID); err != nil {
		return nil, ErrUnauthorized
	}
	return s.waUserFor(ctx, userID)
}

// buildWebAuthn resolves the relying party for requestOrigin. Configured
// values win: an explicit RP ID, then EDITION_PUBLIC_URL, then the first
// configured RP origin. Only with no configured origin at all does the
// request origin choose the relying party, and it must be HTTPS or loopback.
func (s *PasskeyService) buildWebAuthn(requestOrigin string) (*webauthn.WebAuthn, error) {
	origins := s.effectiveOrigins()
	rpID := s.rpID
	if rpID == "" && s.publicURL != "" {
		parsed, err := url.Parse(s.publicURL)
		if err != nil || parsed.Hostname() == "" {
			return nil, ErrInvalidInput
		}
		rpID = parsed.Hostname()
	}
	if rpID == "" && len(origins) > 0 {
		parsed, err := url.Parse(origins[0])
		if err != nil || parsed.Hostname() == "" {
			return nil, ErrInvalidInput
		}
		rpID = parsed.Hostname()
	}
	if rpID == "" {
		origin := normalizeOrigin(requestOrigin)
		if !validPasskeyOrigin(origin) {
			return nil, ErrInvalidInput
		}
		parsed, _ := url.Parse(origin)
		rpID = parsed.Hostname()
		origins = []string{origin}
	} else if len(origins) == 0 {
		if s.publicURL == "" {
			return nil, ErrInvalidInput
		}
		origins = []string{s.publicURL}
	}
	for _, origin := range origins {
		if !validPasskeyOrigin(origin) {
			return nil, ErrInvalidInput
		}
	}
	wa, err := webauthn.New(&webauthn.Config{RPID: rpID, RPDisplayName: passkeyRPDisplayName, RPOrigins: origins})
	if err != nil {
		return nil, ErrInvalidInput
	}
	return wa, nil
}

func (s *PasskeyService) effectiveOrigins() []string {
	if len(s.rpOrigins) > 0 {
		return s.rpOrigins
	}
	if s.publicURL != "" {
		return []string{s.publicURL}
	}
	return nil
}

func normalizeOrigin(raw string) string { return strings.TrimRight(strings.TrimSpace(raw), "/") }

func validPasskeyOrigin(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "https":
		return true
	case "http":
		host := strings.ToLower(parsed.Hostname())
		return host == "localhost" || host == "127.0.0.1"
	default:
		return false
	}
}

func normalizedOriginKey(raw string) (string, bool) {
	parsed, err := url.Parse(normalizeOrigin(raw))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", false
	}
	scheme := strings.ToLower(parsed.Scheme)
	host := strings.ToLower(parsed.Hostname())
	port := parsed.Port()
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		return scheme + "://" + net.JoinHostPort(host, port), true
	}
	return scheme + "://" + host, true
}

func sameOrigin(a, b string) bool {
	first, okA := normalizedOriginKey(a)
	second, okB := normalizedOriginKey(b)
	if !okA || !okB {
		return normalizeOrigin(a) == normalizeOrigin(b)
	}
	return first == second
}

func (s *PasskeyService) pruneChallenges(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `DELETE FROM webauthn_challenges WHERE expires_at <= ?`, db.FormatTime(s.now()))
	return err
}

func (s *PasskeyService) storeChallenge(ctx context.Context, kind string, userID *int64, session *webauthn.SessionData) (string, error) {
	raw, err := json.Marshal(session)
	if err != nil {
		return "", err
	}
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	id := base64.RawURLEncoding.EncodeToString(random)
	var owner any
	if userID != nil {
		owner = *userID
	}
	_, err = s.db.Exec(ctx, `
		INSERT INTO webauthn_challenges (id, kind, user_id, session_json, expires_at)
		VALUES (?, ?, ?, ?, ?)`, id, kind, owner, string(raw), db.FormatTime(s.now().Add(challengeTTL)))
	return id, err
}

// consumeChallenge deletes the challenge and returns its session. A missing,
// expired, or already-consumed challenge is ErrUnauthorized.
func (s *PasskeyService) consumeChallenge(ctx context.Context, challengeID, kind string) (*webauthn.SessionData, *int64, error) {
	if challengeID == "" {
		return nil, nil, ErrUnauthorized
	}
	var (
		owner sql.NullInt64
		raw   string
	)
	err := s.db.WriteQueryRow(ctx, `
		DELETE FROM webauthn_challenges WHERE id = ? AND kind = ? AND expires_at > ?
		RETURNING user_id, session_json`, challengeID, kind, db.FormatTime(s.now())).Scan(&owner, &raw)
	if errors.Is(err, db.ErrNoRows) {
		return nil, nil, ErrUnauthorized
	}
	if err != nil {
		return nil, nil, err
	}
	var session webauthn.SessionData
	if err := json.Unmarshal([]byte(raw), &session); err != nil {
		return nil, nil, err
	}
	var userID *int64
	if owner.Valid {
		userID = &owner.Int64
	}
	return &session, userID, nil
}
