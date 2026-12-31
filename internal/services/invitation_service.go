package services

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"golang.org/x/crypto/bcrypt"

	"windshift/internal/auth"
	"windshift/internal/database"
	"windshift/internal/emailutil"
	"windshift/internal/i18n"
	"windshift/internal/models"
)

var (
	ErrInvitationExpired          = errors.New("invitation has expired")
	ErrInvitationInvalid          = errors.New("invitation is invalid")
	ErrInvitationAlreadyUsed      = errors.New("invitation has already been used")
	ErrInvitationGenerationFailed = errors.New("failed to generate invitation token")
	ErrUserOffboarded             = errors.New("user has been offboarded")
)

const (
	// InvitationExpiry is the duration for which an invitation token is valid
	InvitationExpiry = 7 * 24 * time.Hour
	// InvitationTokenLength is the length of the random bytes for the token
	InvitationTokenLength = 32
)

// InvitationService handles user invitations
type InvitationService struct {
	db         database.Database
	smtpSender TransactionalEmailSender
	baseURL    string
}

// NewInvitationService creates a new invitation service
func NewInvitationService(db database.Database, smtpSender TransactionalEmailSender, baseURL string) *InvitationService {
	return &InvitationService{
		db:         db,
		smtpSender: smtpSender,
		baseURL:    baseURL,
	}
}

// GenerateInvitation creates a new invitation token for a user. Any prior
// outstanding (unused) tokens for the same user are invalidated so that only
// the most recently issued token can be redeemed.
func (s *InvitationService) GenerateInvitation(userID int) (string, error) {
	var offboardedAt, scimDeletedAt sql.NullTime
	var isAgent, scimManaged, ldapManaged bool
	if err := s.db.QueryRow(`
		SELECT offboarded_at, COALESCE(is_agent, false), COALESCE(scim_managed, false),
		       scim_deleted_at, EXISTS(SELECT 1 FROM ldap_user_mappings WHERE user_id = users.id)
		FROM users WHERE id = ?
	`, userID).Scan(&offboardedAt, &isAgent, &scimManaged, &scimDeletedAt, &ldapManaged); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrInvitationInvalid
		}
		return "", fmt.Errorf("failed to check user state: %w", err)
	}
	if offboardedAt.Valid {
		return "", ErrUserOffboarded
	}
	if isAgent || scimManaged || scimDeletedAt.Valid || ldapManaged {
		return "", ErrInvitationInvalid
	}

	// Generate a cryptographically secure random token
	tokenBytes := make([]byte, InvitationTokenLength)
	if _, err := rand.Read(tokenBytes); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvitationGenerationFailed, err)
	}
	token := base64.URLEncoding.EncodeToString(tokenBytes)

	now := time.Now()
	expiresAt := now.Add(InvitationExpiry)

	// Invalidate prior unused tokens for this user before issuing a new one —
	// otherwise an attacker who intercepted an older token could still use it
	// to (re)set the account password.
	if _, err := s.db.ExecWrite(
		`UPDATE user_invitations SET used_at = ? WHERE user_id = ? AND used_at IS NULL`,
		now, userID,
	); err != nil {
		return "", fmt.Errorf("failed to invalidate prior invitation tokens: %w", err)
	}

	query := `
		INSERT INTO user_invitations (user_id, token, expires_at, created_at)
		VALUES (?, ?, ?, ?)
	`
	if _, err := s.db.ExecWrite(query, userID, hashTokenAtRest(token), expiresAt, now); err != nil {
		return "", fmt.Errorf("failed to store invitation token: %w", err)
	}

	slog.Debug("invitation generated", slog.String("component", "invitation"), slog.Int("user_id", userID))
	return token, nil
}

// SendInvitationEmail sends the invitation email to the user. If the service
// was constructed without an SMTP sender (e.g. tests, CLI), this is a no-op
// rather than a panic — callers already treat a returned error as soft.
func (s *InvitationService) SendInvitationEmail(user *models.User, token string) error {
	if user.IsAgent {
		return ErrRecipientIsAgent
	}
	if s.smtpSender == nil {
		return ErrSMTPNotConfigured
	}
	firstName := user.FirstName
	if firstName == "" {
		firstName = "there"
	}
	locale := i18n.Normalize(user.Language)
	url := fmt.Sprintf("%s/set-password/%s", s.baseURL, token)
	return s.smtpSender.SendTransactional(user.Email, locale, emailutil.TemplateInvitation, struct {
		FirstName     string
		InvitationURL string
		ExpiresIn     string
	}{firstName, url, i18n.HumanizeDuration(locale, InvitationExpiry)})
}

// VerifyInvitation validates an invitation token and returns the user info
func (s *InvitationService) VerifyInvitation(token string) (*models.User, error) {
	// Find invitation by token. Offboarded users are excluded: their
	// surviving tokens must not resolve, so verify and accept both reject
	// with the generic invalid-invitation contract.
	query := `
		SELECT i.id, i.user_id, i.expires_at, i.used_at,
		       u.email, u.username, u.first_name, u.last_name, u.is_active
		FROM user_invitations i
		JOIN users u ON i.user_id = u.id
		WHERE i.token = ? AND u.offboarded_at IS NULL AND u.scim_deleted_at IS NULL
		  AND COALESCE(u.is_agent, false) = false
		  AND COALESCE(u.scim_managed, false) = false
		  AND NOT EXISTS (SELECT 1 FROM ldap_user_mappings m WHERE m.user_id = u.id)
	`

	var invitationID int
	var userID int
	var expiresAt time.Time
	var usedAt sql.NullTime
	var user models.User

	err := s.db.QueryRow(query, hashTokenAtRest(token)).Scan(
		&invitationID, &userID, &expiresAt, &usedAt,
		&user.Email, &user.Username, &user.FirstName, &user.LastName, &user.IsActive,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrInvitationInvalid
		}
		return nil, fmt.Errorf("failed to validate invitation: %w", err)
	}

	user.ID = userID

	// Check if already used
	if usedAt.Valid {
		return nil, ErrInvitationAlreadyUsed
	}

	// Check if expired
	if time.Now().After(expiresAt) {
		return nil, ErrInvitationExpired
	}

	return &user, nil
}

// AcceptInvitation sets the user's password and marks the invitation as used
func (s *InvitationService) AcceptInvitation(token, password string) error {
	// 1. Verify invitation
	user, err := s.VerifyInvitation(token)
	if err != nil {
		return err
	}

	// An already-activated account must not be re-passworded via an invitation
	// token. A stale token slipping past GenerateInvitation's invalidation
	// (race, restored backup, etc.) would otherwise overwrite the password.
	if user.IsActive {
		return ErrInvitationAlreadyUsed
	}

	// 2. Hash password
	if err := auth.ValidatePasswordLength(password); err != nil {
		return err
	}
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}

	tokenHash := hashTokenAtRest(token)
	now := time.Now()
	if err := database.WithTx(s.db, func(tx database.Tx) error {
		res, err := tx.Exec(`
			UPDATE user_invitations SET used_at = ?
			WHERE token = ? AND used_at IS NULL AND expires_at > ?
		`, now, tokenHash, now)
		if err != nil {
			return fmt.Errorf("failed to mark invitation as used: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			var usedAt sql.NullTime
			var expiresAt time.Time
			err := tx.QueryRow(`SELECT used_at, expires_at FROM user_invitations WHERE token = ?`, tokenHash).Scan(&usedAt, &expiresAt)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrInvitationInvalid
			}
			if err != nil {
				return fmt.Errorf("failed to classify invitation: %w", err)
			}
			if usedAt.Valid {
				return ErrInvitationAlreadyUsed
			}
			if now.After(expiresAt) {
				return ErrInvitationExpired
			}
			return ErrInvitationAlreadyUsed
		}

		var isActive, isAgent, scimManaged, ldapManaged bool
		var offboardedAt, scimDeletedAt sql.NullTime
		if err := tx.QueryRow(`
			SELECT COALESCE(is_active, false), COALESCE(is_agent, false),
			       COALESCE(scim_managed, false), offboarded_at, scim_deleted_at,
			       EXISTS(SELECT 1 FROM ldap_user_mappings WHERE user_id = users.id)
			FROM users WHERE id = ?
		`, user.ID).Scan(&isActive, &isAgent, &scimManaged, &offboardedAt, &scimDeletedAt, &ldapManaged); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrInvitationInvalid
			}
			return fmt.Errorf("failed to recheck user state: %w", err)
		}
		if offboardedAt.Valid || scimDeletedAt.Valid || isAgent || scimManaged || ldapManaged {
			return ErrInvitationInvalid
		}
		if isActive {
			return ErrInvitationAlreadyUsed
		}

		res, err = tx.Exec(`
			UPDATE users
			SET password_hash = ?, requires_password_reset = false, email_verified = true, is_active = true, updated_at = ?
			WHERE id = ? AND is_active = false AND offboarded_at IS NULL AND scim_deleted_at IS NULL
			  AND COALESCE(is_agent, false) = false
			  AND COALESCE(scim_managed, false) = false
			  AND NOT EXISTS (SELECT 1 FROM ldap_user_mappings m WHERE m.user_id = users.id)
		`, string(hashedPassword), now, user.ID)
		if err != nil {
			return fmt.Errorf("failed to update user password: %w", err)
		}
		if affected, err := res.RowsAffected(); err != nil {
			return err
		} else if affected != 1 {
			return ErrInvitationAlreadyUsed
		}
		return nil
	}); err != nil {
		return err
	}

	slog.Info("invitation accepted", slog.String("component", "invitation"), slog.Int("user_id", user.ID), slog.String("email", user.Email))
	return nil
}
