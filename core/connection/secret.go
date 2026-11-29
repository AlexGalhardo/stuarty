package connection

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The formats of the credential documents (SDD-014 section 14.7, SDD-000 section 23).
const (
	FormatGDrive = "stuarty-gdrive"
	FormatFigma  = "stuarty-figma"
	FormatMCP    = "stuarty-mcp-server"
)

// MaxSecretDocument is the largest credential document, the size of a vault entry (SDD-014 section 3).
const MaxSecretDocument = 16 << 10

// The Google scopes of a Drive connection (SDD-014 section 14.2).
const (
	ScopeDriveReadonly = "https://www.googleapis.com/auth/drive.readonly"
	ScopeDriveFile     = "https://www.googleapis.com/auth/drive.file"
)

// The Figma OAuth scopes the sign-in asks for (SDD-014 section 14.3).
const (
	ScopeFigmaFileContent = "file_content:read"
	ScopeFigmaCurrentUser = "current_user:read"
)

// Figma credential modes.
const (
	FigmaAuthToken = "token"
	FigmaAuthOAuth = "oauth"
)

// DriveSecret is the credential document of a google_drive connection.
type DriveSecret struct {
	Format       string `json:"format"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	// RefreshToken is empty until the sign-in is finished.
	RefreshToken string `json:"refresh_token"`
	// AllowExport is the person's choice to let finished exports go to Drive; it adds the scope drive.file.
	AllowExport bool `json:"allow_export"`
	// Account is shown on the card; text of the account, so untrusted.
	Account string `json:"account"`
}

// FigmaSecret is the credential document of a figma connection.
type FigmaSecret struct {
	Format string `json:"format"`
	Auth   string `json:"auth"`
	// Token is the personal access token (Auth token).
	Token        string `json:"token"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresAt    string `json:"expires_at"`
}

const (
	maxClientField = 256
	maxTokenField  = 4096
	maxAccount     = 120
)

// decode reads a credential document strictly: one JSON object, no unknown member, no trailing data.
func decode(raw []byte, into any) *FieldError {
	if len(raw) == 0 || len(raw) > MaxSecretDocument {
		return bad("secret", "must be a JSON document of 1 to %d bytes", MaxSecretDocument)
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	if err := dec.Decode(into); err != nil {
		// The text of a decoding error can quote the input, which holds a credential: say only where.
		return bad("secret", "is not a valid credential document")
	}

	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return bad("secret", "has data after the document")
	}

	return nil
}

// plain checks a value that goes into a header or a form: no white space and no control character.
func plain(path, v string, minLen, maxLen int) *FieldError {
	if len(v) < minLen || len(v) > maxLen {
		return bad(path, "must be %d to %d bytes", minLen, maxLen)
	}

	if !utf8.ValidString(v) ||
		strings.ContainsFunc(v, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return bad(path, "must have no white space or control character")
	}

	return nil
}

// ParseDriveSecret reads and checks the document of a google_drive connection.
func ParseDriveSecret(raw []byte) (DriveSecret, *FieldError) {
	var s DriveSecret
	if ferr := decode(raw, &s); ferr != nil {
		return DriveSecret{}, ferr
	}

	if s.Format != FormatGDrive {
		return DriveSecret{}, bad("secret.format", "must be %s", FormatGDrive)
	}

	for _, f := range []struct {
		path string
		v    string
		min  int
		max  int
	}{
		{"secret.client_id", s.ClientID, 1, maxClientField},
		{"secret.client_secret", s.ClientSecret, 1, maxClientField},
		{"secret.refresh_token", s.RefreshToken, 0, maxTokenField},
	} {
		if f.min == 0 && f.v == "" {
			continue
		}

		if ferr := plain(f.path, f.v, f.min, f.max); ferr != nil {
			return DriveSecret{}, ferr
		}
	}

	if n := utf8.RuneCountInString(s.Account); n > maxAccount || strings.ContainsFunc(s.Account, unicode.IsControl) {
		return DriveSecret{}, bad(
			"secret.account",
			"must be at most %d characters with no control character",
			maxAccount,
		)
	}

	return s, nil
}

// Marshal writes the document.
func (s DriveSecret) Marshal() ([]byte, error) {
	s.Format = FormatGDrive

	return json.Marshal(s) //nolint:gosec // G117: this is the vault document; it goes only into the vault
}

// Scopes are the Google scopes the sign-in asks for. Nothing in a request can raise them: only
// AllowExport, set by the person, adds drive.file.
func (s DriveSecret) Scopes() []string {
	if s.AllowExport {
		return []string{ScopeDriveReadonly, ScopeDriveFile}
	}

	return []string{ScopeDriveReadonly}
}

// ParseFigmaSecret reads and checks the document of a figma connection.
func ParseFigmaSecret(raw []byte) (FigmaSecret, *FieldError) {
	var s FigmaSecret
	if ferr := decode(raw, &s); ferr != nil {
		return FigmaSecret{}, ferr
	}

	if s.Format != FormatFigma {
		return FigmaSecret{}, bad("secret.format", "must be %s", FormatFigma)
	}

	switch s.Auth {
	case FigmaAuthToken:
		if ferr := plain("secret.token", s.Token, 1, maxTokenField); ferr != nil {
			return FigmaSecret{}, ferr
		}

		if s.ClientID != "" || s.ClientSecret != "" || s.AccessToken != "" || s.RefreshToken != "" ||
			s.ExpiresAt != "" {
			return FigmaSecret{}, bad("secret.auth", "a personal access token has no OAuth members")
		}
	case FigmaAuthOAuth:
		if s.Token != "" {
			return FigmaSecret{}, bad("secret.token", "an OAuth connection has no personal access token")
		}

		if ferr := figmaOAuth(s); ferr != nil {
			return FigmaSecret{}, ferr
		}
	default:
		return FigmaSecret{}, bad("secret.auth", "must be %s or %s", FigmaAuthToken, FigmaAuthOAuth)
	}

	return s, nil
}

func figmaOAuth(s FigmaSecret) *FieldError {
	for _, f := range []struct {
		path string
		v    string
		min  int
		max  int
	}{
		{"secret.client_id", s.ClientID, 1, maxClientField},
		{"secret.client_secret", s.ClientSecret, 1, maxClientField},
		{"secret.access_token", s.AccessToken, 0, maxTokenField},
		{"secret.refresh_token", s.RefreshToken, 0, maxTokenField},
	} {
		if f.min == 0 && f.v == "" {
			continue
		}

		if ferr := plain(f.path, f.v, f.min, f.max); ferr != nil {
			return ferr
		}
	}

	if s.ExpiresAt != "" {
		if _, err := time.Parse(time.RFC3339, s.ExpiresAt); err != nil {
			return bad("secret.expires_at", "must be a time in RFC 3339")
		}
	}

	return nil
}

// Marshal writes the document.
func (s FigmaSecret) Marshal() ([]byte, error) {
	s.Format = FormatFigma

	return json.Marshal(s) //nolint:gosec // G117: this is the vault document; it goes only into the vault
}

// Scopes are the OAuth scopes the sign-in of a Figma app asks for.
func (FigmaSecret) Scopes() []string {
	return []string{ScopeFigmaFileContent, ScopeFigmaCurrentUser}
}
