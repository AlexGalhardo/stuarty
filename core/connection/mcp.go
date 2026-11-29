package connection

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The transports of an external MCP server (SDD-014 section 14.4).
const (
	TransportStdio = "stdio"
	TransportHTTP  = "http"
)

// Limits of a definition (SDD-014 section 14.4).
const (
	MaxCommand      = 1024
	MaxArgs         = 32
	MaxArg          = 1024
	MaxEnv          = 16
	MaxEnvValue     = 1024
	MaxAllowedTools = 100
	MaxToolName     = 128
)

var (
	envName  = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,63}$`)
	toolName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
	winDrive = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
)

// secretWords are the parts of a variable name that mark a secret.
var secretWords = []string{"KEY", "TOKEN", "SECRET", "PASSWORD", "PASSWD", "CREDENTIAL", "AUTH"}

// shells are the programs that would turn the arguments into a script (SDD-007 section 6.1: no shell),
// then the launchers, which run another program named in their arguments.
var shells = []string{
	"sh", "bash", "zsh", "dash", "fish", "csh", "tcsh", "ksh", "ash", "cmd", "powershell", "powershell_ise", "pwsh",
	"wsl", "env", "busybox", "sudo", "doas", "nohup", "setsid", "xargs", "wscript", "cscript", "mshta", "rundll32",
}

// scriptExtensions are the files Windows runs through cmd.exe or a script host when they are started.
var scriptExtensions = []string{".bat", ".cmd", ".ps1", ".vbs", ".wsf"}

// hidden is true for a character that does not show or that reorders the text around it. The person
// approves the command by reading it, so what is shown must be what is run.
func hidden(r rune) bool {
	return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) || r == utf8.RuneError
}

// MCPServer is the credential document of an mcp_server connection: the definition of the server.
type MCPServer struct {
	Format    string `json:"format"`
	Transport string `json:"transport"`
	// Preset is "", or the id of a preset; it is a label, and sets nothing.
	Preset string `json:"preset"`
	// Command is the absolute path of the executable of a stdio server.
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
	// Token is the bearer token of an http server.
	Token string `json:"token"`
	// ReadOnly refuses every tool whose annotation readOnlyHint is not true; it can only narrow.
	ReadOnly bool `json:"read_only"`
	// AllowedTools are the only tools that may be called; empty means none.
	AllowedTools []string `json:"allowed_tools"`
	// ShareWithAgents is the person's choice to give the server to hosted agent sessions; off by default.
	ShareWithAgents bool `json:"share_with_agents"`
}

// Errors of CanCall.
var (
	ErrToolNotListed   = errors.New("connection: the server does not list that tool")
	ErrToolNotAllowed  = errors.New("connection: the tool is not in the list of allowed tools")
	ErrToolNotReadOnly = errors.New("connection: the connection allows only tools the server says are read-only")
)

// ParseMCPServer reads and checks the definition of an external MCP server.
func ParseMCPServer(raw []byte) (MCPServer, *FieldError) {
	var s MCPServer
	if ferr := decode(raw, &s); ferr != nil {
		return MCPServer{}, ferr
	}

	if s.Format != FormatMCP {
		return MCPServer{}, bad("secret.format", "must be %s", FormatMCP)
	}

	if s.Preset != "" {
		if _, ok := PresetByID(s.Preset); !ok {
			return MCPServer{}, bad("secret.preset", "is not a known preset")
		}
	}

	if ferr := s.checkTransport(); ferr != nil {
		return MCPServer{}, ferr
	}

	if ferr := s.checkTools(); ferr != nil {
		return MCPServer{}, ferr
	}

	return s, nil
}

// Check applies the rules of a definition that was not read from a document: the transport, the command,
// the arguments, the environment and the list of tools. A client calls it before it starts anything.
func (s MCPServer) Check() *FieldError {
	if ferr := s.checkTransport(); ferr != nil {
		return ferr
	}

	return s.checkTools()
}

func (s MCPServer) checkTransport() *FieldError {
	switch s.Transport {
	case TransportStdio:
		if s.Token != "" {
			return bad("secret.token", "a stdio server has no bearer token")
		}

		return s.checkStdio()
	case TransportHTTP:
		if s.Command != "" || len(s.Args) > 0 || len(s.Env) > 0 {
			return bad("secret.command", "an http server has no command, arguments or environment")
		}

		if s.Token != "" {
			return plain("secret.token", s.Token, 1, maxTokenField)
		}

		return nil
	default:
		return bad("secret.transport", "must be %s or %s", TransportStdio, TransportHTTP)
	}
}

func (s MCPServer) checkStdio() *FieldError {
	if ferr := CheckCommand(s.Command); ferr != nil {
		return ferr
	}

	if len(s.Args) > MaxArgs {
		return bad("secret.args", "at most %d arguments", MaxArgs)
	}

	for i, a := range s.Args {
		if len(a) > MaxArg || strings.ContainsFunc(a, hidden) {
			return bad(
				fmt.Sprintf("secret.args[%d]", i), "at most %d bytes, with no control or invisible character", MaxArg,
			)
		}
	}

	if len(s.Env) > MaxEnv {
		return bad("secret.env", "at most %d variables", MaxEnv)
	}

	for name, v := range s.Env {
		if ferr := checkEnv(name, v); ferr != nil {
			return ferr
		}
	}

	return nil
}

func (s MCPServer) checkTools() *FieldError {
	if len(s.AllowedTools) > MaxAllowedTools {
		return bad("secret.allowed_tools", "at most %d tools", MaxAllowedTools)
	}

	seen := map[string]bool{}

	for i, t := range s.AllowedTools {
		if !toolName.MatchString(t) {
			return bad(fmt.Sprintf("secret.allowed_tools[%d]", i), "must be 1 to %d of A-Z a-z 0-9 _ - .", MaxToolName)
		}

		if seen[t] {
			return bad(fmt.Sprintf("secret.allowed_tools[%d]", i), "is listed twice")
		}

		seen[t] = true
	}

	return nil
}

// CheckCommand checks the executable of a stdio server: one absolute path with no control character,
// no relative segment, not a shell and not a script. That the file exists and is a regular file is
// checked by the service, which resolves a bare name when the definition is written (SDD-014 14.4).
func CheckCommand(cmd string) *FieldError {
	if cmd == "" || len(cmd) > MaxCommand || strings.ContainsFunc(cmd, hidden) {
		return bad(
			"secret.command",
			"must be an absolute path of at most %d bytes, with no control or invisible character",
			MaxCommand,
		)
	}

	if len(cmd) > 1 && strings.ContainsRune(`/\`, rune(cmd[0])) && strings.ContainsRune(`/\`, rune(cmd[1])) {
		return bad("secret.command", "must be a file of this machine, not a network or device path")
	}

	if !AbsolutePath(cmd) {
		return bad("secret.command", "must be an absolute path; a bare name is resolved when the server is added")
	}

	for seg := range strings.FieldsFuncSeq(cmd, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == "." || seg == ".." {
			return bad("secret.command", "must not have a . or .. segment")
		}
	}

	base := cmd[strings.LastIndexAny(cmd, `/\`)+1:]
	lower := strings.ToLower(base)

	for _, ext := range scriptExtensions {
		if strings.HasSuffix(lower, ext) {
			return bad("secret.command", "must be an executable, not a %s script", ext)
		}
	}

	stem := strings.TrimSuffix(lower, ".exe")
	if slices.Contains(shells, stem) {
		return bad("secret.command", "must not be a shell or a launcher: there is no shell, the arguments are an array")
	}

	// Windows adds an extension of PATHEXT to a name that has none (server starts server.bat), drops the dots
	// and spaces at its end (cmd.exe. is cmd.exe) and reads a colon as a stream of another file. A whole name
	// that ends in .exe leaves nothing for it to change.
	if winDrive.MatchString(cmd) && (!strings.HasSuffix(lower, ".exe") || strings.Contains(cmd[2:], ":")) {
		return bad("secret.command", "a program on Windows must be named in full, and end in .exe")
	}

	return nil
}

// AbsolutePath says whether p is absolute on one of the systems the product runs on: a rooted path, or a
// drive path of Windows. It does not depend on the system it runs on; the service also checks that the
// path is absolute on its own system. A network or device path is not accepted by CheckCommand: opening
// one connects to another machine, which is not a destination the person connected (ADR-0032).
func AbsolutePath(p string) bool {
	return len(p) > 1 && p[0] == '/' || winDrive.MatchString(p)
}

func checkEnv(name, v string) *FieldError {
	path := "secret.env." + name

	if !envName.MatchString(name) {
		return bad("secret.env", "a variable name is A-Z, 0-9 and _, at most 64 characters")
	}

	if strings.HasPrefix(name, "STUARTY_") || strings.HasPrefix(name, "VUKEM_") || name == "APP_KEY" ||
		secretName(name) {
		return bad(path, "a variable of Stuarty or one that looks like a secret is never given to a server")
	}

	if len(v) > MaxEnvValue || strings.ContainsFunc(v, hidden) {
		return bad(path, "at most %d bytes, with no control or invisible character", MaxEnvValue)
	}

	return nil
}

// SecretName says whether an environment variable name marks a secret.
func SecretName(name string) bool { return secretName(strings.ToUpper(name)) }

func secretName(name string) bool {
	for _, w := range secretWords {
		if strings.Contains(name, w) {
			return true
		}
	}

	return false
}

// baseEnv are the variables copied from the process into the environment of a server.
var baseEnv = []string{
	"PATH",
	"SystemRoot",
	"TEMP",
	"TMP",
	"HOME",
	"USERPROFILE",
	"APPDATA",
	"LOCALAPPDATA",
	"LANG",
	"LC_ALL",
}

// BaseEnv lists the variables of the allowlist.
func BaseEnv() []string { return slices.Clone(baseEnv) }

// BuildEnv builds the environment of a stdio server: the allowlist read through lookup, then the
// entries of the definition. Nothing else of the process is inherited, so no STUARTY_ variable and no
// credential of the caller reaches the child. The entries are sorted so that the result is stable.
func (s MCPServer) BuildEnv(lookup func(string) (string, bool)) []string {
	out := make([]string, 0, len(baseEnv)+len(s.Env))

	for _, name := range baseEnv {
		// The names of a definition are upper case, and Windows does not tell SYSTEMROOT from SystemRoot: the
		// entry of the definition is the only one.
		if _, own := s.Env[strings.ToUpper(name)]; own {
			continue
		}

		if v, ok := lookup(name); ok && !strings.ContainsRune(v, 0) {
			out = append(out, name+"="+v)
		}
	}

	for name, v := range s.Env {
		out = append(out, name+"="+v)
	}

	slices.Sort(out)

	return out
}

// CanCall decides whether a tool may be called (SDD-014 section 14.4). listed says that the server
// returned the tool in the list the client has just read, and readOnlyHint is the claim of the server
// about it. Only the list the person wrote widens what may be called; the claim only narrows.
func (s MCPServer) CanCall(name string, listed, readOnlyHint bool) error {
	switch {
	case !toolName.MatchString(name) || !listed:
		return ErrToolNotListed
	case !slices.Contains(s.AllowedTools, name):
		return ErrToolNotAllowed
	case s.ReadOnly && !readOnlyHint:
		return ErrToolNotReadOnly
	default:
		return nil
	}
}

// Marshal writes the definition.
func (s MCPServer) Marshal() ([]byte, error) {
	s.Format = FormatMCP

	return jsonMarshal(s)
}

// ValidToolName says whether a name is one the MCP specification allows for a tool.
func ValidToolName(name string) bool { return toolName.MatchString(name) }
