//go:build darwin

package common

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os/exec"
	"strconv"
	"strings"
	"syscall"

	gnet "github.com/shirou/gopsutil/v4/net"
)

type lsofCommand func(context.Context, string, ...string) ([]byte, []byte, error)

type lsofConnectionSource struct {
	command lsofCommand
}

var _ connectionSource = lsofConnectionSource{}

func newConnectionSource() connectionSource {
	return lsofConnectionSource{command: runLsofCommand}
}

func (s lsofConnectionSource) ConnectionsWithContext(ctx context.Context, _ string) ([]gnet.ConnectionStat, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	stdout, stderr, commandErr := s.command(ctx, "lsof", "-a", "-nP", "-iTCP", "-iUDP", "-FpcPnT")
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if isEmptyLsofNoMatch(commandErr, stdout, stderr) {
		return []gnet.ConnectionStat{}, nil
	}
	if commandErr != nil {
		return nil, lsofCommandError(commandErr, stderr)
	}
	if len(stderr) != 0 {
		detail := strings.TrimSpace(string(stderr))
		if detail == "" {
			detail = "command wrote to stderr"
		}
		return nil, fmt.Errorf("lsof: %s", detail)
	}

	stats, err := parseLsofOutput(stdout)
	if err != nil {
		return nil, fmt.Errorf("parse lsof output: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return stats, nil
}

func runLsofCommand(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

func isEmptyLsofNoMatch(err error, stdout, stderr []byte) bool {
	if err == nil || len(stdout) != 0 || len(stderr) != 0 {
		return false
	}
	var exitErr interface{ ExitCode() int }
	return errors.As(err, &exitErr) && exitErr.ExitCode() == 1
}

func lsofCommandError(err error, stderr []byte) error {
	if detail := strings.TrimSpace(string(stderr)); detail != "" {
		return fmt.Errorf("lsof: %s: %w", detail, err)
	}
	return fmt.Errorf("lsof: %w", err)
}

type lsofRecord struct {
	pid                  int32
	pidSeen              bool
	processHasDescriptor bool
	descriptor           *lsofDescriptor
}

type lsofDescriptor struct {
	stat         gnet.ConnectionStat
	protocolSeen bool
	nameSeen     bool
	stateSeen    bool
}

func parseLsofOutput(output []byte) ([]gnet.ConnectionStat, error) {
	stats := make([]gnet.ConnectionStat, 0)
	var record lsofRecord

	flushDescriptor := func() error {
		if record.descriptor == nil {
			return nil
		}
		descriptor := record.descriptor
		if !descriptor.protocolSeen || !descriptor.nameSeen {
			return fmt.Errorf("PID %d FD %d is missing protocol or address", record.pid, descriptor.stat.Fd)
		}
		if descriptor.stat.Type == uint32(syscall.SOCK_STREAM) && !descriptor.stateSeen {
			return fmt.Errorf("PID %d FD %d is missing TCP state", record.pid, descriptor.stat.Fd)
		}
		stats = append(stats, descriptor.stat)
		record.descriptor = nil
		return nil
	}
	flushProcess := func() error {
		if err := flushDescriptor(); err != nil {
			return err
		}
		if record.pidSeen && !record.processHasDescriptor {
			return fmt.Errorf("PID %d has no socket records", record.pid)
		}
		record = lsofRecord{}
		return nil
	}

	for index, rawLine := range strings.Split(string(output), "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		if line == "" {
			continue
		}
		field, value := line[0], line[1:]
		switch field {
		case 'p':
			if err := flushProcess(); err != nil {
				return nil, err
			}
			pid, err := strconv.ParseInt(value, 10, 32)
			if err != nil || pid < 0 {
				return nil, fmt.Errorf("line %d: invalid PID %q", index+1, value)
			}
			record = lsofRecord{pid: int32(pid), pidSeen: true}
		case 'f':
			if err := flushDescriptor(); err != nil {
				return nil, err
			}
			if !record.pidSeen {
				return nil, fmt.Errorf("line %d: file descriptor without PID", index+1)
			}
			fd, err := parseLsofFD(value)
			if err != nil {
				return nil, fmt.Errorf("line %d: invalid file descriptor %q", index+1, value)
			}
			record.descriptor = &lsofDescriptor{stat: gnet.ConnectionStat{Fd: fd, Pid: record.pid}}
			record.processHasDescriptor = true
		case 'P':
			if record.descriptor == nil {
				return nil, fmt.Errorf("line %d: protocol without file descriptor", index+1)
			}
			if record.descriptor.protocolSeen {
				return nil, fmt.Errorf("line %d: duplicate protocol", index+1)
			}
			switch value {
			case "TCP":
				record.descriptor.stat.Type = uint32(syscall.SOCK_STREAM)
			case "UDP":
				record.descriptor.stat.Type = uint32(syscall.SOCK_DGRAM)
			default:
				return nil, fmt.Errorf("line %d: unsupported protocol %q", index+1, value)
			}
			record.descriptor.protocolSeen = true
		case 'n':
			if record.descriptor == nil || !record.descriptor.protocolSeen {
				return nil, fmt.Errorf("line %d: address without protocol", index+1)
			}
			if record.descriptor.nameSeen {
				return nil, fmt.Errorf("line %d: duplicate socket address", index+1)
			}
			local, remote, family, err := parseLsofAddresses(value)
			if err != nil {
				return nil, fmt.Errorf("line %d: invalid socket address %q: %w", index+1, value, err)
			}
			record.descriptor.stat.Family = family
			record.descriptor.stat.Laddr = local
			record.descriptor.stat.Raddr = remote
			record.descriptor.nameSeen = true
		case 'T':
			if strings.HasPrefix(value, "QR=") || strings.HasPrefix(value, "QS=") {
				continue
			}
			if record.descriptor == nil || !record.descriptor.nameSeen {
				return nil, fmt.Errorf("line %d: TCP state without socket address", index+1)
			}
			if record.descriptor.stat.Type != uint32(syscall.SOCK_STREAM) {
				return nil, fmt.Errorf("line %d: TCP state for non-TCP socket", index+1)
			}
			if record.descriptor.stateSeen {
				return nil, fmt.Errorf("line %d: duplicate TCP state", index+1)
			}
			state := strings.TrimPrefix(value, "ST=")
			if state == "" {
				return nil, fmt.Errorf("line %d: empty TCP state", index+1)
			}
			record.descriptor.stat.Status = state
			record.descriptor.stateSeen = true
		}
	}
	if err := flushProcess(); err != nil {
		return nil, err
	}
	return stats, nil
}

func parseLsofFD(value string) (uint32, error) {
	if value != "" && strings.ContainsRune("urw", rune(value[len(value)-1])) {
		value = value[:len(value)-1]
	}
	fd, err := strconv.ParseUint(value, 10, 32)
	return uint32(fd), err
}

func parseLsofAddresses(value string) (gnet.Addr, gnet.Addr, uint32, error) {
	parts := strings.Split(value, "->")
	if len(parts) > 2 {
		return gnet.Addr{}, gnet.Addr{}, 0, fmt.Errorf("too many endpoints")
	}
	local, family, err := parseLsofEndpoint(parts[0])
	if err != nil {
		return gnet.Addr{}, gnet.Addr{}, 0, err
	}
	var remote gnet.Addr
	if len(parts) == 2 {
		remote, _, err = parseLsofEndpoint(parts[1])
		if err != nil {
			return gnet.Addr{}, gnet.Addr{}, 0, err
		}
	}
	return local, remote, family, nil
}

func parseLsofEndpoint(value string) (gnet.Addr, uint32, error) {
	host, portText, err := net.SplitHostPort(value)
	if err != nil {
		return gnet.Addr{}, 0, err
	}
	if host == "" {
		return gnet.Addr{}, 0, fmt.Errorf("empty host")
	}

	bracketed := strings.HasPrefix(value, "[")
	family := uint32(syscall.AF_INET)
	if host == "*" {
		if bracketed {
			family = uint32(syscall.AF_INET6)
		}
	} else {
		address, err := netip.ParseAddr(host)
		if err != nil {
			return gnet.Addr{}, 0, fmt.Errorf("invalid IP %q: %w", host, err)
		}
		if bracketed {
			if address.Is4() {
				return gnet.Addr{}, 0, fmt.Errorf("bracketed IPv4 address %q", host)
			}
			family = uint32(syscall.AF_INET6)
		} else if !address.Is4() {
			return gnet.Addr{}, 0, fmt.Errorf("unbracketed IPv6 address %q", host)
		}
	}

	var port uint32
	if portText != "*" {
		parsed, err := strconv.ParseUint(portText, 10, 16)
		if err != nil {
			return gnet.Addr{}, 0, fmt.Errorf("invalid port %q: %w", portText, err)
		}
		port = uint32(parsed)
	}
	return gnet.Addr{IP: host, Port: port}, family, nil
}
