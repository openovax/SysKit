package domain

import (
	"errors"
	"time"
)

// SSHKey is one key pair on the machine, as the SSH page reads it. A file
// this tool generated lives in the managed directory and is editable; any
// other key is shown read-only.
type SSHKey struct {
	// Name is the private key's file name, without the .pub suffix.
	Name string
	// PrivatePath and PublicPath are the files, PublicPath empty when the
	// machine has no .pub beside the key.
	PrivatePath string
	PublicPath  string
	// Managed is set for a key in the ssh directory's managed subdirectory,
	// which this tool generated and can edit.
	Managed bool
	// Type is the key's ssh type, as "ssh-ed25519" or "ssh-rsa".
	Type string
	// Bits is the key's size when it is known, else zero.
	Bits int
	// Fingerprint is the SHA256 fingerprint, empty when the key is encrypted
	// and has no .pub beside it.
	Fingerprint string
	// Comment is the .pub file's comment, which names who the key is for.
	Comment string
	// Encrypted reports a private key that opens with a passphrase.
	Encrypted bool
	// PermState is what the private key's permissions allow.
	PermState PermState
	// PermDetail names what is too open, when PermState says so.
	PermDetail string
	// InAgent reports that ssh-agent holds this key, and AgentKnown whether
	// this machine could say at all: no agent or no ssh-add is unknown, not
	// "not loaded".
	InAgent    bool
	AgentKnown bool
}

// PermState is what one private key's file permissions allow.
type PermState int

const (
	// PermUnknown is a state this build could not read, as on a platform
	// without the check.
	PermUnknown PermState = iota
	// PermOK is a key only its owner may read, which ssh accepts.
	PermOK
	// PermOpen is a key others may read, which ssh refuses.
	PermOpen
)

// SSHKeySpec is what a generated key is asked to be.
type SSHKeySpec struct {
	// Name is the key's purpose, as "github_work": the files are
	// <name>_<algorithm>.
	Name string
	// Algorithm is "ed25519" or "rsa".
	Algorithm string
	// Comment is the .pub comment, usually user@host.
	Comment string
	// Passphrase encrypts the private key when not empty. It is never
	// stored.
	Passphrase string
}

// SSHHost is one Host block of an ssh config: the patterns it matches and
// the values a person set in it.
type SSHHost struct {
	// Pattern is the block's Host value, as written (it may list several
	// patterns or a wildcard).
	Pattern string
	// HostName, User, Port and IdentityFiles are the block's own values,
	// empty when it sets none: the config's first-match-wins is not
	// resolved here.
	HostName      string
	User          string
	Port          string
	IdentityFiles []string
	// Source is the file the block was read from.
	Source string
	// Managed reports a block this tool wrote, which it can unbind.
	Managed bool
}

// SSHKeyChanges is what EditKey should make of one key. An empty Name keeps
// the file name; a nil Comment keeps the comment. An encrypted key keeps its
// passphrase unless NewPassphrase replaces it or RemovePassphrase drops it.
type SSHKeyChanges struct {
	Name             string
	Comment          *string
	OldPassphrase    string
	NewPassphrase    string
	RemovePassphrase bool
}

// SSHTarget is the account a remote action connects to. The password and
// the key passphrase live in memory for the one connection.
type SSHTarget struct {
	Host          string
	User          string
	Port          string
	Password      string
	KeyPath       string
	KeyPassphrase string
}

// SSHHostKeyState is what known_hosts says about a host's key.
type SSHHostKeyState int

const (
	// SSHHostKeyUnknown is a host known_hosts does not name yet.
	SSHHostKeyUnknown SSHHostKeyState = iota
	// SSHHostKeyKnown is a host whose key matches known_hosts.
	SSHHostKeyKnown
	// SSHHostKeyChanged is a host whose key differs from known_hosts.
	SSHHostKeyChanged
)

// SSHProbe is what a connection attempt learned before it executed
// anything: the server's key and what known_hosts says of it, plus the
// authentication error when the credentials were not accepted.
type SSHProbe struct {
	Fingerprint string
	State       SSHHostKeyState
	AuthError   string
}

// SSHStep is one step of a connection diagnosis: what it tried, how long it
// took and what it said.
type SSHStep struct {
	// Kind is "resolve", "connect", "handshake" or "auth".
	Kind     string
	Detail   string
	Duration time.Duration
	Failed   bool
}

// SSHDiagnosis is the steps of one connection attempt, in order.
type SSHDiagnosis struct {
	Steps   []SSHStep
	HostKey string
}

// SSH remote action refusals.
var (
	// ErrSSHHostKeyChanged reports a server key that differs from the one
	// known_hosts holds, which this tool never overrides.
	ErrSSHHostKeyChanged = errors.New("the server's host key changed")
	// ErrSSHAuthUnavailable reports a target with neither a password nor a
	// key to authenticate with.
	ErrSSHAuthUnavailable = errors.New("no password or key was given")
)

// SSH key editing refusals the page reports in the reader's language.
var (
	// ErrSSHKeyInUse reports a key a bound host uses, which cannot be
	// deleted before the binding is removed.
	ErrSSHKeyInUse = errors.New("a host is bound to that key")
	// ErrSSHKeyReferenced reports a key the user's own ssh config names,
	// which this tool never rewrites.
	ErrSSHKeyReferenced = errors.New("the user's ssh config names that key")
	// ErrSSHHostInvalid reports a host name that is not a plain pattern.
	ErrSSHHostInvalid = errors.New("the host is not a plain name or pattern")
	// ErrSSHHostWildcard reports a pattern that matches more than one host,
	// which a key binding must not carry: it would apply to every match.
	ErrSSHHostWildcard = errors.New("the host pattern is a wildcard")
	// ErrSSHHostExists reports a managed Host block with that pattern.
	ErrSSHHostExists = errors.New("a managed host block with that pattern already exists")
	// ErrSSHPassphrase reports a key that does not open with the passphrase
	// given.
	ErrSSHPassphrase = errors.New("the passphrase does not open the key")
)

// SSH key generation refusals the page reports in the reader's language.
var (
	// ErrSSHKeyExists reports a name already taken by a key or its .pub.
	ErrSSHKeyExists = errors.New("an ssh key with that name already exists")
	// ErrSSHNameInvalid reports a name that is not a plain file name.
	ErrSSHNameInvalid = errors.New("the name is not plain lowercase letters, digits, '-' and '_'")
	// ErrSSHAlgorithm reports an algorithm this build does not generate.
	ErrSSHAlgorithm = errors.New("unsupported ssh key algorithm")
)
