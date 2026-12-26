package httpapi

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	rules "github.com/AlexGalhardo/stuarty/core/account"
	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/account"
	"github.com/AlexGalhardo/stuarty/service/pathguard"
	"github.com/AlexGalhardo/stuarty/service/workspace"
	"github.com/AlexGalhardo/stuarty/web/app/auth"

	"github.com/AlexGalhardo/vukem/web"
)

// accountPaths are the routes of the local account that answer with no credential: the state, the sign-in and
// the recovery by backup code (SDD-007 section 3.9 item 7). The creation, the logout and the settings need a caller.
var accountPaths = map[string]string{
	BasePathAuth + "/account":         http.MethodGet,
	BasePathAuth + "/account/login":   http.MethodPost,
	BasePathAuth + "/account/recover": http.MethodPost,
}

// BasePathAuth is the prefix of the routes that turn a credential into a session.
const BasePathAuth = "/auth"

func accountOpen(r *http.Request) bool {
	method, ok := accountPaths[r.URL.Path]

	return ok && method == r.Method
}

type accountStateOut struct {
	State    string `json:"state"              doc:"none (no account yet), locked or unlocked."`
	Username string `json:"username,omitempty"`
	// IdleLockMinutes is the idle lock, 0 meaning off; shown to a person only.
	IdleLockMinutes *int `json:"idle_lock_minutes,omitempty"`
	// Email, BackupCodesLeft and TOTPEnabled come with the settings, which only a person reads.
	Email           string `json:"email,omitempty"`
	BackupCodesLeft *int   `json:"backup_codes_left,omitempty"`
	TOTPEnabled     *bool  `json:"totp_enabled,omitempty"`
	// TwoFactorRequired is true on login when the password matched and a 6-digit TOTP code is needed next.
	TwoFactorRequired bool `json:"two_factor_required,omitempty"`
}

type accountCreateIn struct {
	Username     string `json:"username"`
	Email        string `json:"email"`
	Password     string `json:"password"`
	Confirmation string `json:"confirmation"`
}

type accountCreateOut struct {
	BackupCodes []string `json:"backup_codes" doc:"Shown once. They are not stored and cannot be shown again."`
	// FormerFolder names the folder of the former workspace that an adoption by copy left in clear text outside
	// the workspace; Stuarty does not delete it, so the page tells the person (VV-379).
	FormerFolder string `json:"former_folder,omitempty" doc:"A folder with a copy of the workspace in clear text, when the adoption left one."`
}

type accountLoginIn struct {
	Identity   string `json:"identity"              doc:"The username or the e-mail address."`
	Password   string `json:"password"`
	TOTPCode   string `json:"totp_code,omitempty"   doc:"Optional 6-digit authenticator code when TOTP 2FA is enabled."`
	RememberMe *bool  `json:"remember_me,omitempty" doc:"Keep the session active across restarts (defaults to true when omitted)."`
}

type accountTOTPSetupOut struct {
	Secret string `json:"secret" doc:"Base32 secret to enter manually in an authenticator app."`
	URI    string `json:"uri"    doc:"otpauth://totp URI for QR code scanning."`
}

type accountTOTPEnableIn struct {
	Code string `json:"code" doc:"Current 6-digit code from the authenticator app."`
}

type accountTOTPDisableIn struct {
	Password string `json:"password"`
}

type accountRecoverIn struct {
	BackupCode   string `json:"backup_code"  doc:"One of the backup codes, or the recovery key of an older account."`
	Password     string `json:"password"`
	Confirmation string `json:"confirmation"`
}

type accountPasswordIn struct {
	Current      string `json:"current"`
	Password     string `json:"password"`
	Confirmation string `json:"confirmation"`
}

type accountBackupCodesIn struct {
	Password string `json:"password"`
}

type accountBackupCodesOut struct {
	BackupCodes []string `json:"backup_codes" doc:"Shown once. They replace the earlier codes, which open nothing any more."`
}

type accountUsernameIn struct {
	Password string `json:"password"`
	Username string `json:"username" doc:"4 to 16 lowercase letters a to z."`
}

type accountSettingsIn struct {
	IdleLockMinutes int `json:"idle_lock_minutes" doc:"0 turns the idle lock off; at most 1440."`
}

type accountBackupPathIn struct {
	Path string `json:"path" doc:"Absolute path of the .zip backup archive."`
}

type accountBackupExportOut struct {
	Path      string `json:"path"`
	Files     int    `json:"files"`
	Bytes     int64  `json:"bytes"`
	CreatedAt string `json:"created_at"`
}

type accountBackupRestoreOut struct {
	Files           int    `json:"files"`
	CreatedAt       string `json:"created_at"`
	StuartyVersion  string `json:"stuarty_version"`
	RestartRequired bool   `json:"restart_required"`
}

// accountOr is the manager of the account, or the answer of a route that does not exist in this mode.
func (h *apiHandler) accountOr() (*account.Manager, error) {
	if h.Account == nil {
		return nil, notInThisModeLocal()
	}

	return h.Account, nil
}

// notInThisModeLocal answers the routes of the local account where there is none (network mode), the way a
// route that does not exist would.
func notInThisModeLocal() error {
	return &service.Error{Code: command.CodeNotFound, Message: "this route exists in local mode only."}
}

// person is a caller that typed the password in a browser (SDD-007 section 3.9 item 5).
func person(c *web.Ctx) error {
	if caller, ok := service.CallerFrom(c.Context()); !ok || !caller.Browser {
		return &service.Error{
			Code: service.CodePrivilegedSession, Message: "only a person signed in with the password can do this.",
			Hint: "sign in with your password in the app",
		}
	}

	return nil
}

func (h *apiHandler) accountState(c *web.Ctx, _ noIn) (accountStateOut, error) {
	m, err := h.accountOr()
	if err != nil {
		return accountStateOut{}, err
	}

	c.SetHeader("Cache-Control", "no-store")

	return accountStateOut{State: string(m.State()), Username: m.Username()}, nil
}

func (h *apiHandler) accountCreate(c *web.Ctx, in accountCreateIn) (accountCreateOut, error) {
	m, err := h.accountOr()
	if err != nil {
		return accountCreateOut{}, err
	}

	// Only the person's own browser creates the account: the one that `stuarty open` or the desktop shell opened,
	// which holds the session cookie. A bearer caller (the local token of an agent, a key, a hosted agent) never
	// does, or it would set the password and sign in as a person (VV-378, SDD-007 section 3.9 item 7).
	if caller, ok := service.CallerFrom(c.Context()); !ok || caller.Actor != "local:"+auth.UILabel ||
		!slices.Contains(caller.Scopes, service.ScopeAdmin) {
		return accountCreateOut{}, &service.Error{
			Code: service.CodeForbidden, Message: "only a person opening Stuarty can create the account.",
			Hint: "run stuarty open, or use the desktop window, and create the account there",
		}
	}

	// On a large workspace the creation outlasts the write timeout of the server, and its answer is the recovery
	// key, which exists nowhere else: it must reach the person whatever the time.
	rc := http.NewResponseController(c.Writer())
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})

	codes, err := m.Create(c.Context(), rules.Input{
		Username: in.Username, Email: in.Email, Password: in.Password, Confirmation: in.Confirmation,
	}, h.AccountApply)
	if err != nil {
		return accountCreateOut{}, accountError(err)
	}

	c.SetHeader("Cache-Control", "no-store")

	return accountCreateOut{BackupCodes: codes, FormerFolder: h.Workspace.FormerCopy()}, nil
}

func (h *apiHandler) accountLogin(c *web.Ctx, in accountLoginIn) (accountStateOut, error) {
	m, err := h.accountOr()
	if err != nil {
		return accountStateOut{}, err
	}

	if err := m.LoginWithTOTP(c.Context(), in.Identity, in.Password, in.TOTPCode); err != nil {
		if errors.Is(err, account.ErrTOTPRequired) {
			c.SetHeader("Cache-Control", "no-store")

			return accountStateOut{
				State:             string(m.State()),
				Username:          m.Username(),
				TwoFactorRequired: true,
			}, nil
		}

		return accountStateOut{}, accountError(err)
	}

	remember := in.RememberMe == nil || *in.RememberMe
	if err := h.startPersonSessionWithRemember(c, remember); err != nil {
		m.Lock()

		return accountStateOut{}, err
	}

	minutes := m.IdleLockMinutes()
	totp := m.TOTPEnabled()

	return accountStateOut{
		State: string(m.State()), Username: m.Username(), IdleLockMinutes: &minutes, TOTPEnabled: &totp,
	}, nil
}

func (h *apiHandler) accountRecover(c *web.Ctx, in accountRecoverIn) (accountStateOut, error) {
	m, err := h.accountOr()
	if err != nil {
		return accountStateOut{}, err
	}

	if err := m.Recover(c.Context(), in.BackupCode, in.Password, in.Confirmation); err != nil {
		return accountStateOut{}, accountError(err)
	}

	// A new password ends the sessions the old one opened, as a change does.
	h.Sessions.Clear()

	if err := h.startPersonSession(c); err != nil {
		m.Lock()

		return accountStateOut{}, err
	}

	minutes := m.IdleLockMinutes()

	return accountStateOut{State: string(m.State()), Username: m.Username(), IdleLockMinutes: &minutes}, nil
}

// accountLogout locks the studio: the keys are wiped, every session ends, and the cookie is cleared.
func (h *apiHandler) accountLogout(c *web.Ctx, _ noIn) (accountStateOut, error) {
	m, err := h.accountOr()
	if err != nil {
		return accountStateOut{}, err
	}

	if err := person(c); err != nil {
		return accountStateOut{}, err
	}

	m.Lock()
	h.Sessions.Clear()
	h.clearSessionCookie(c)
	c.SetHeader("Cache-Control", "no-store")

	return accountStateOut{State: string(m.State()), Username: m.Username()}, nil
}

// accountPassword changes the password; the other sessions end, and the caller gets a new one.
func (h *apiHandler) accountPassword(c *web.Ctx, in accountPasswordIn) (accountStateOut, error) {
	m, err := h.accountOr()
	if err != nil {
		return accountStateOut{}, err
	}

	if err := person(c); err != nil {
		return accountStateOut{}, err
	}

	if err := m.ChangePassword(c.Context(), in.Current, in.Password, in.Confirmation); err != nil {
		return accountStateOut{}, accountError(err)
	}

	h.Sessions.Clear()

	if err := h.startPersonSession(c); err != nil {
		m.Lock()

		return accountStateOut{}, err
	}

	minutes := m.IdleLockMinutes()

	return accountStateOut{State: string(m.State()), Username: m.Username(), IdleLockMinutes: &minutes}, nil
}

// accountBackupCodes replaces the backup codes, for a person who spent, lost or exposed them (VV-382). The codes
// are in this answer only.
func (h *apiHandler) accountBackupCodes(c *web.Ctx, in accountBackupCodesIn) (accountBackupCodesOut, error) {
	m, err := h.accountOr()
	if err != nil {
		return accountBackupCodesOut{}, err
	}

	if err := person(c); err != nil {
		return accountBackupCodesOut{}, err
	}

	codes, err := m.NewBackupCodes(c.Context(), in.Password)
	if err != nil {
		return accountBackupCodesOut{}, accountError(err)
	}

	c.SetHeader("Cache-Control", "no-store")

	return accountBackupCodesOut{BackupCodes: codes}, nil
}

func (h *apiHandler) accountUsername(c *web.Ctx, in accountUsernameIn) (accountStateOut, error) {
	m, err := h.accountOr()
	if err != nil {
		return accountStateOut{}, err
	}

	if err := person(c); err != nil {
		return accountStateOut{}, err
	}

	if err := m.ChangeUsername(c.Context(), in.Password, in.Username); err != nil {
		return accountStateOut{}, accountError(err)
	}

	return accountStateOut{State: string(m.State()), Username: m.Username()}, nil
}

func (h *apiHandler) accountSettingsGet(c *web.Ctx, _ noIn) (accountStateOut, error) {
	m, err := h.accountOr()
	if err != nil {
		return accountStateOut{}, err
	}

	if err := person(c); err != nil {
		return accountStateOut{}, err
	}

	minutes := m.IdleLockMinutes()

	left, err := m.BackupCodesLeft(c.Context())
	if err != nil {
		return accountStateOut{}, accountError(err)
	}

	totp := m.TOTPEnabled()

	return accountStateOut{
		State: string(m.State()), Username: m.Username(), IdleLockMinutes: &minutes,
		Email: m.Email(), BackupCodesLeft: &left, TOTPEnabled: &totp,
	}, nil
}

func (h *apiHandler) accountTOTPSetup(c *web.Ctx, _ noIn) (accountTOTPSetupOut, error) {
	m, err := h.accountOr()
	if err != nil {
		return accountTOTPSetupOut{}, err
	}

	if err := person(c); err != nil {
		return accountTOTPSetupOut{}, err
	}

	secret, uri, err := m.SetupTOTP()
	if err != nil {
		return accountTOTPSetupOut{}, accountError(err)
	}

	c.SetHeader("Cache-Control", "no-store")

	return accountTOTPSetupOut{Secret: secret, URI: uri}, nil
}

func (h *apiHandler) accountTOTPEnable(c *web.Ctx, in accountTOTPEnableIn) (accountStateOut, error) {
	m, err := h.accountOr()
	if err != nil {
		return accountStateOut{}, err
	}

	if err := person(c); err != nil {
		return accountStateOut{}, err
	}

	if err := m.EnableTOTP(c.Context(), in.Code); err != nil {
		return accountStateOut{}, accountError(err)
	}

	totp := m.TOTPEnabled()

	return accountStateOut{State: string(m.State()), Username: m.Username(), TOTPEnabled: &totp}, nil
}

func (h *apiHandler) accountTOTPDisable(c *web.Ctx, in accountTOTPDisableIn) (accountStateOut, error) {
	m, err := h.accountOr()
	if err != nil {
		return accountStateOut{}, err
	}

	if err := person(c); err != nil {
		return accountStateOut{}, err
	}

	if err := m.DisableTOTP(c.Context(), in.Password); err != nil {
		return accountStateOut{}, accountError(err)
	}

	totp := m.TOTPEnabled()

	return accountStateOut{State: string(m.State()), Username: m.Username(), TOTPEnabled: &totp}, nil
}

func (h *apiHandler) accountSettings(c *web.Ctx, in accountSettingsIn) (accountStateOut, error) {
	m, err := h.accountOr()
	if err != nil {
		return accountStateOut{}, err
	}

	if err := person(c); err != nil {
		return accountStateOut{}, err
	}

	if err := m.SetIdleLock(c.Context(), in.IdleLockMinutes); err != nil {
		return accountStateOut{}, accountError(err)
	}

	minutes := m.IdleLockMinutes()

	return accountStateOut{State: string(m.State()), Username: m.Username(), IdleLockMinutes: &minutes}, nil
}

// backupPath is the archive path a person chose, checked by the workspace before any file is touched.
func (h *apiHandler) backupPath(path string, use workspace.ArchiveUse) (string, error) {
	checked, err := h.Workspace.ArchivePath(strings.TrimSpace(path), use)
	if pe, ok := errors.AsType[*pathguard.Error](err); ok {
		return "", &service.Error{Code: pe.Code, Path: "path", Message: pe.Message, Hint: pe.Hint}
	}

	return checked, err
}

func (h *apiHandler) accountBackupExport(c *web.Ctx, in accountBackupPathIn) (accountBackupExportOut, error) {
	if _, err := h.accountOr(); err != nil {
		return accountBackupExportOut{}, err
	}

	if err := person(c); err != nil {
		return accountBackupExportOut{}, err
	}

	if h.BackupSnapshot == nil {
		return accountBackupExportOut{}, &service.Error{
			Code: command.CodeInvalidState, Message: "backup export is not available in this process.",
		}
	}

	dest, err := h.backupPath(in.Path, workspace.ArchiveWrite)
	if err != nil {
		return accountBackupExportOut{}, err
	}

	rc := http.NewResponseController(c.Writer())
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})

	summary, err := workspace.BackupZip(c.Context(), workspace.BackupOptions{
		Dir:      h.Workspace,
		Out:      dest,
		Version:  h.Version,
		Now:      h.Now,
		Snapshot: h.BackupSnapshot,
	})
	if err != nil {
		return accountBackupExportOut{}, &service.Error{
			Code: command.CodeInvalidState, Message: err.Error(),
		}
	}

	c.SetHeader("Cache-Control", "no-store")

	return accountBackupExportOut{
		Path:      summary.Path,
		Files:     summary.Files,
		Bytes:     summary.Bytes,
		CreatedAt: summary.CreatedAt,
	}, nil
}

func (h *apiHandler) accountBackupRestore(c *web.Ctx, in accountBackupPathIn) (accountBackupRestoreOut, error) {
	m, err := h.accountOr()
	if err != nil {
		return accountBackupRestoreOut{}, err
	}

	// Allow restore when signed in as a person (Settings -> Workspace) OR on first launch before an
	// account exists (Create Account after a fresh reinstall), strictly for the local desktop UI caller.
	if m.State() == account.StateNone {
		if caller, ok := service.CallerFrom(c.Context()); !ok || caller.Actor != "local:"+auth.UILabel ||
			!slices.Contains(caller.Scopes, service.ScopeAdmin) {
			return accountBackupRestoreOut{}, &service.Error{
				Code: service.CodeForbidden, Message: "only a person opening Stuarty can restore a backup.",
			}
		}
	} else if err := person(c); err != nil {
		return accountBackupRestoreOut{}, err
	}

	src, err := h.backupPath(in.Path, workspace.ArchiveRead)
	if err != nil {
		return accountBackupRestoreOut{}, err
	}

	rc := http.NewResponseController(c.Writer())
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})

	manifest, err := workspace.StageRestoreZip(c.Context(), h.Workspace, src)
	if err != nil {
		code := command.CodeInvalidState
		if errors.Is(err, workspace.ErrBackupInvalid) {
			code = command.CodeValidation
		}

		return accountBackupRestoreOut{}, &service.Error{Code: code, Message: err.Error()}
	}

	c.SetHeader("Cache-Control", "no-store")

	return accountBackupRestoreOut{
		Files:           len(manifest.Files),
		CreatedAt:       manifest.CreatedAt,
		StuartyVersion:  manifest.StuartyVersion,
		RestartRequired: true,
	}, nil
}

// startPersonSession makes a persistent session of a person: privileged, in the cookie of this browser.
func (h *apiHandler) startPersonSession(c *web.Ctx) error {
	return h.startPersonSessionWithRemember(c, true)
}

// startPersonSessionWithRemember makes the session of a person: privileged, in the cookie of this browser.
// When remember is false, the cookie is session-scoped (MaxAge 0) and capped server-side at auth.SessionShortMax
// instead of persisting for auth.SessionMaxAge.
func (h *apiHandler) startPersonSessionWithRemember(c *web.Ctx, remember bool) error {
	var (
		id  string
		err error
	)

	if remember {
		id, err = h.Sessions.Create(true)
	} else {
		id, err = h.Sessions.CreateWithMax(true, auth.SessionShortMax)
	}

	if err != nil {
		return err
	}

	maxAge := 0
	if remember {
		maxAge = auth.SessionMaxAge
	}

	h.setSessionCookie(c, id, maxAge)
	c.SetHeader("Cache-Control", "no-store")

	return nil
}

// accountError maps the errors of the account to the envelope of the product. None of them holds a value that
// was typed.
func accountError(err error) error {
	if ve, ok := errors.AsType[*account.ValidationError](err); ok {
		fields := make([]map[string]string, 0, len(ve.Problems))
		for _, p := range ve.Problems {
			fields = append(fields, map[string]string{"field": p.Field, "reason": p.Reason})
		}

		return &service.Error{
			Code: command.CodeValidation, Message: "some fields of the account are not valid.",
			Hint: "fix each field and send it again", Details: map[string]any{"fields": fields},
		}
	}

	if rl, ok := errors.AsType[*account.RateLimitedError](err); ok {
		seconds := int(rl.RetryAfter/time.Second) + 1

		return &service.Error{
			Code: service.CodeRateLimited, Message: "too many failed attempts.", Retryable: true,
			Hint: "wait a minute and try again", Details: map[string]any{"retry_after": seconds},
		}
	}

	switch {
	case errors.Is(err, account.ErrWrongPassword):
		return &service.Error{Code: service.CodeUnauthorized, Message: "the username or the password is not right."}
	case errors.Is(err, account.ErrWrongBackupCode):
		return &service.Error{Code: service.CodeUnauthorized, Message: "the backup code is not right."}
	case errors.Is(err, account.ErrInvalidTOTP):
		return &service.Error{Code: service.CodeUnauthorized, Message: "the 6-digit authenticator code is not right."}
	case errors.Is(err, account.ErrTOTPAlreadyEnabled):
		return &service.Error{
			Code: command.CodeInvalidState, Message: "two-factor authentication is already enabled.",
		}
	case errors.Is(err, account.ErrTOTPNotSetup):
		return &service.Error{
			Code: command.CodeInvalidState, Message: "start two-factor setup first.",
		}
	case errors.Is(err, account.ErrExists):
		return &service.Error{
			Code: command.CodeInvalidState, Message: "an account exists already.", Hint: "sign in with it",
		}
	case errors.Is(err, account.ErrLocked):
		return &service.Error{
			Code: service.CodeLocked, Message: "Stuarty is locked: unlock Stuarty with your password.",
			Hint: "unlock Stuarty with your password", Details: map[string]any{"reason": "locked"},
		}
	case errors.Is(err, account.ErrNoAccount):
		return &service.Error{Code: command.CodeNotFound, Message: "there is no account yet.", Hint: "create it first"}
	}

	return err
}
