package service

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/openovax/syskit/internal/domain"
)

// The ssh config: the Host blocks the page lists, and the include file this
// tool writes for the keys it binds. The user's own config is only ever
// given one line — an Include of the managed directory — and only after a
// timestamped backup; everything else in it stays byte for byte.

// SSHIncludeLine is the line added to the user's config so that the managed
// blocks are read.
const SSHIncludeLine = "Include ~/.ssh/config.d/*"

// SSHDir is where the ssh config lives, relative to the ssh directory.
const SSHManagedConfigName = "syskit.conf"

// ConfigPath is the user's ssh config.
func (s *SSHService) ConfigPath() (string, error) {
	root, err := s.provider.SSHDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "config"), nil
}

// ManagedConfigPath is the include file this tool writes: the Host blocks
// that bind a key to a host.
func (s *SSHService) ManagedConfigPath() (string, error) {
	root, err := s.provider.SSHDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "config.d", SSHManagedConfigName), nil
}

// Hosts lists the Host blocks of the user's config and of the managed one.
// The config's first-match-wins is not resolved here: a block shows its own
// values.
func (s *SSHService) Hosts(ctx context.Context) ([]domain.SSHHost, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	configPath, err := s.ConfigPath()
	if err != nil {
		return nil, err
	}
	managedPath, err := s.ManagedConfigPath()
	if err != nil {
		return nil, err
	}
	hosts := make([]domain.SSHHost, 0, 8)
	for _, file := range []struct {
		path    string
		managed bool
	}{
		{managedPath, true},
		{configPath, false},
	} {
		data, err := os.ReadFile(file.path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		hosts = append(hosts, parseSSHHostBlocks(data, file.path, file.managed)...)
	}
	return hosts, nil
}

// BindKey writes the key as host's identity into the managed config, and
// adds the Include line to the user's config when it is missing (after a
// backup). The returned flag says whether the user's config was touched.
func (s *SSHService) BindKey(ctx context.Context, host string, key domain.SSHKey) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	host = strings.TrimSpace(host)
	if !validSSHHost(host) {
		return false, domain.ErrSSHHostInvalid
	}
	// A pattern such as * or a? matches many hosts; a binding on it would
	// change how every one of them authenticates.
	if strings.ContainsAny(host, "*?!") {
		return false, domain.ErrSSHHostWildcard
	}
	configPath, err := s.ConfigPath()
	if err != nil {
		return false, err
	}
	managedPath, err := s.ManagedConfigPath()
	if err != nil {
		return false, err
	}
	includeAdded, err := ensureSSHInclude(configPath)
	if err != nil {
		return false, err
	}
	hosts, err := s.managedHosts(managedPath)
	if err != nil {
		return includeAdded, err
	}
	found := false
	for i := range hosts {
		if hosts[i].Pattern == host {
			hosts[i].IdentityFiles = []string{key.PrivatePath}
			found = true
		}
	}
	if !found {
		hosts = append(hosts, domain.SSHHost{Pattern: host, IdentityFiles: []string{key.PrivatePath}})
	}
	if err := writeManagedHosts(managedPath, hosts); err != nil {
		return includeAdded, err
	}
	return includeAdded, nil
}

// UnbindKey removes the binding the managed config holds for host. A block
// that says nothing else goes with it; one that sets HostName, User or Port
// stays, without an identity.
func (s *SSHService) UnbindKey(ctx context.Context, host string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	managedPath, err := s.ManagedConfigPath()
	if err != nil {
		return err
	}
	hosts, err := s.managedHosts(managedPath)
	if err != nil {
		return err
	}
	for i := range hosts {
		if hosts[i].Pattern != host {
			continue
		}
		if len(hosts[i].IdentityFiles) == 0 {
			return nil
		}
		hosts[i].IdentityFiles = nil
		if hosts[i].HostName == "" && hosts[i].User == "" && hosts[i].Port == "" {
			hosts = append(hosts[:i], hosts[i+1:]...)
		}
		return writeManagedHosts(managedPath, hosts)
	}
	return nil
}

// SaveHost writes one managed Host block. oldPattern names the block a
// rename replaces; an empty one adds a block. A pattern already used by
// another managed block is refused, and so is a block ssh could not read.
func (s *SSHService) SaveHost(ctx context.Context, host domain.SSHHost, oldPattern string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	host.Pattern = strings.TrimSpace(host.Pattern)
	host.HostName = strings.TrimSpace(host.HostName)
	host.User = strings.TrimSpace(host.User)
	host.Port = strings.TrimSpace(host.Port)
	if !validSSHHost(host.Pattern) || !validSSHOptionValue(host.HostName) ||
		!validSSHOptionValue(host.User) || !validSSHPort(host.Port) {
		return domain.ErrSSHHostInvalid
	}
	identities := make([]string, 0, len(host.IdentityFiles))
	for _, identity := range host.IdentityFiles {
		identity = strings.TrimSpace(identity)
		if identity == "" {
			continue
		}
		if strings.ContainsAny(identity, "\r\n\"") {
			return domain.ErrSSHHostInvalid
		}
		identities = append(identities, identity)
	}
	host.IdentityFiles = identities

	managedPath, err := s.ManagedConfigPath()
	if err != nil {
		return err
	}
	hosts, err := s.managedHosts(managedPath)
	if err != nil {
		return err
	}
	for _, existing := range hosts {
		if existing.Pattern == host.Pattern && existing.Pattern != oldPattern {
			return domain.ErrSSHHostExists
		}
	}
	replaced := false
	if oldPattern != "" {
		for i := range hosts {
			if hosts[i].Pattern == oldPattern {
				hosts[i] = host
				replaced = true
				break
			}
		}
	}
	if !replaced {
		hosts = append(hosts, host)
	}
	if configPath, pathErr := s.ConfigPath(); pathErr == nil {
		if _, err := ensureSSHInclude(configPath); err != nil {
			return err
		}
	}
	return writeManagedHosts(managedPath, hosts)
}

// DeleteHost removes one managed Host block. A pattern the managed file
// does not hold is left as it is.
func (s *SSHService) DeleteHost(ctx context.Context, pattern string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	managedPath, err := s.ManagedConfigPath()
	if err != nil {
		return err
	}
	hosts, err := s.managedHosts(managedPath)
	if err != nil {
		return err
	}
	kept := hosts[:0]
	for _, host := range hosts {
		if host.Pattern != pattern {
			kept = append(kept, host)
		}
	}
	if len(kept) == len(hosts) {
		return nil
	}
	return writeManagedHosts(managedPath, kept)
}

// BoundKeyPath is the identity the managed config binds to host, when one
// is bound: the key a passwordless dialog should start from.
func (s *SSHService) BoundKeyPath(host string) (string, bool, error) {
	managedPath, err := s.ManagedConfigPath()
	if err != nil {
		return "", false, err
	}
	bindings, err := s.managedBindings(managedPath)
	if err != nil {
		return "", false, err
	}
	identity, ok := bindings[host]
	return identity, ok, nil
}

// managedHosts reads the managed config as Host blocks.
func (s *SSHService) managedHosts(managedPath string) ([]domain.SSHHost, error) {
	data, err := os.ReadFile(managedPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return parseSSHHostBlocks(data, managedPath, true), nil
}

// managedBindings reads the managed config as host -> first identity file.
func (s *SSHService) managedBindings(managedPath string) (map[string]string, error) {
	hosts, err := s.managedHosts(managedPath)
	if err != nil {
		return nil, err
	}
	bindings := make(map[string]string, len(hosts))
	for _, host := range hosts {
		if len(host.IdentityFiles) > 0 {
			bindings[host.Pattern] = host.IdentityFiles[0]
		}
	}
	return bindings, nil
}

// writeManagedHosts writes the blocks, sorted by pattern, with the header
// that says who owns the file.
func writeManagedHosts(managedPath string, hosts []domain.SSHHost) error {
	sort.Slice(hosts, func(i, j int) bool { return hosts[i].Pattern < hosts[j].Pattern })
	var text strings.Builder
	text.WriteString("# Written by SysKit. Hosts, key bindings and passwordless setups from its SSH page.\n")
	for _, host := range hosts {
		text.WriteString("\nHost " + host.Pattern + "\n")
		if host.HostName != "" {
			text.WriteString("  HostName " + quoteSSHConfig(host.HostName) + "\n")
		}
		if host.User != "" {
			text.WriteString("  User " + quoteSSHConfig(host.User) + "\n")
		}
		if host.Port != "" {
			text.WriteString("  Port " + host.Port + "\n")
		}
		for _, identity := range host.IdentityFiles {
			text.WriteString("  IdentityFile " + quoteSSHConfig(identity) + "\n")
		}
		if len(host.IdentityFiles) > 0 {
			text.WriteString("  IdentitiesOnly yes\n")
		}
	}
	if err := os.MkdirAll(filepath.Dir(managedPath), 0o700); err != nil {
		return err
	}
	return writeFileAtomic(managedPath, []byte(text.String()), 0o644)
}

// validSSHOptionValue reports a HostName or User a config line can carry.
func validSSHOptionValue(value string) bool {
	return value == "" || validSSHHost(value)
}

// validSSHPort reports a Port ssh accepts.
func validSSHPort(port string) bool {
	if port == "" {
		return true
	}
	n, err := strconv.Atoi(port)
	return err == nil && n > 0 && n < 65536
}

// referencesKey reports whether the user's own config names path in an
// IdentityFile line.
func (s *SSHService) referencesKey(path string) (bool, error) {
	configPath, err := s.ConfigPath()
	if err != nil {
		return false, err
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	root, err := s.provider.SSHDir()
	if err != nil {
		return false, err
	}
	home, _ := os.UserHomeDir()
	for _, host := range parseSSHHostBlocks(data, configPath, false) {
		for _, identity := range host.IdentityFiles {
			if sshIdentityMatches(identity, root, home, path) {
				return true, nil
			}
		}
	}
	return false, nil
}

// sshIdentityMatches reports whether a config IdentityFile names path.
// A relative name is read both ways ssh may read it, from the ssh
// directory and from the home directory: a wrong answer here would let a
// rename or a delete break the config that named it.
func sshIdentityMatches(identity, sshDir, home, path string) bool {
	if expanded := expandSSHPath(identity); expanded != identity {
		return sameSSHPath(expanded, path)
	}
	if filepath.IsAbs(identity) {
		return sameSSHPath(identity, path)
	}
	if sshDir != "" && sameSSHPath(filepath.Join(sshDir, identity), path) {
		return true
	}
	if home != "" && sameSSHPath(filepath.Join(home, identity), path) {
		return true
	}
	return sameSSHPath(identity, path)
}

// expandSSHPath turns a config path into one comparable with a real path:
// a leading ~ is the home directory; anything else is left as written.
func expandSSHPath(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			rest := strings.TrimPrefix(strings.TrimPrefix(path, "~"), "/")
			rest = strings.TrimPrefix(rest, `\`)
			return filepath.Join(home, rest)
		}
	}
	return path
}

// ConfigHasInclude reports whether the user's config already includes the
// managed directory, which decides whether a binding is about to add a
// line to it.
func (s *SSHService) ConfigHasInclude() (bool, error) {
	configPath, err := s.ConfigPath()
	if err != nil {
		return false, err
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	return hasSSHInclude(data), nil
}

// hasSSHInclude reports whether a config includes a config.d directory.
func hasSSHInclude(data []byte) bool {
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) == 0 || !strings.EqualFold(fields[0], "include") {
			continue
		}
		if strings.Contains(strings.Join(fields[1:], " "), "config.d") {
			return true
		}
	}
	return false
}

// ensureSSHInclude adds the Include line to the user's config when it is
// missing, after a timestamped backup. It reports whether it wrote.
func ensureSSHInclude(configPath string) (bool, error) {
	data, err := os.ReadFile(configPath)
	missing := os.IsNotExist(err)
	if err != nil && !missing {
		return false, err
	}
	if hasSSHInclude(data) {
		return false, nil
	}
	if len(data) > 0 {
		backup := configPath + ".syskit-backup-" + time.Now().UTC().Format("20060102T150405")
		if err := os.WriteFile(backup, data, 0o600); err != nil {
			return false, err
		}
	}
	addition := []byte(SSHIncludeLine + "\n")
	if len(data) > 0 {
		if data[len(data)-1] != '\n' {
			addition = append([]byte("\n"), addition...)
		}
	}
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		return false, err
	}
	if err := writeFileAtomic(configPath, append(data, addition...), 0o644); err != nil {
		return false, err
	}
	return true, nil
}

// parseSSHHostBlocks reads Host blocks, with the values each sets itself.
func parseSSHHostBlocks(data []byte, source string, managed bool) []domain.SSHHost {
	var hosts []domain.SSHHost
	current := -1
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		fields := strings.Fields(trimmed)
		keyword := strings.ToLower(fields[0])
		value := strings.TrimSpace(strings.Join(fields[1:], " "))
		switch keyword {
		case "host":
			hosts = append(hosts, domain.SSHHost{Pattern: value, Source: source, Managed: managed})
			current = len(hosts) - 1
		case "match":
			// A Match block is conditional, not a Host block.
			current = -1
		case "hostname":
			if current >= 0 && hosts[current].HostName == "" {
				hosts[current].HostName = unquoteSSHConfig(value)
			}
		case "user":
			if current >= 0 && hosts[current].User == "" {
				hosts[current].User = unquoteSSHConfig(value)
			}
		case "port":
			if current >= 0 && hosts[current].Port == "" {
				hosts[current].Port = unquoteSSHConfig(value)
			}
		case "identityfile":
			if current >= 0 {
				hosts[current].IdentityFiles = append(hosts[current].IdentityFiles, unquoteSSHConfig(value))
			}
		}
	}
	return hosts
}

// validSSHHost reports a pattern a Host line may take: one word, no quotes
// or comments, and not something ssh would read as an option.
func validSSHHost(host string) bool {
	if host == "" || len(host) > 255 || strings.HasPrefix(host, "-") {
		return false
	}
	return !strings.ContainsAny(host, " \t\"'#")
}

// quoteSSHConfig quotes a value that a space in it would otherwise split.
func quoteSSHConfig(value string) string {
	if strings.ContainsAny(value, " \t") {
		return `"` + value + `"`
	}
	return value
}

// unquoteSSHConfig removes the double quotes a config value may carry.
func unquoteSSHConfig(value string) string {
	return strings.Trim(value, `"`)
}
