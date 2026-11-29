package common

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/openovax/syskit/internal/domain"
)

type FileQuery struct {
	Path string
	Info os.FileInfo
}

func PrepareFileQuery(path string) (FileQuery, error) {
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return FileQuery{}, ClassifyPermission(err)
	}
	absolutePath = filepath.Clean(absolutePath)

	info, err := os.Stat(absolutePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return FileQuery{Path: absolutePath}, nil
		}
		return FileQuery{}, ClassifyPermission(err)
	}

	resolvedPath, err := filepath.EvalSymlinks(absolutePath)
	if err != nil {
		return FileQuery{}, ClassifyPermission(err)
	}
	return FileQuery{Path: resolvedPath, Info: info}, nil
}

func (q FileQuery) Matches(candidatePath, statPath string) (bool, error) {
	if q.Info != nil {
		info, err := os.Stat(statPath)
		if err == nil {
			return os.SameFile(q.Info, info), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return false, ClassifyPermission(err)
		}
	}

	absolutePath, err := filepath.Abs(candidatePath)
	if err != nil {
		return false, ClassifyPermission(err)
	}
	return q.Path == filepath.Clean(absolutePath), nil
}

func POSIXAccess(flags uint32) string {
	switch flags & 3 {
	case 0:
		return "read"
	case 1:
		return "write"
	case 2:
		return "read-write"
	default:
		return ""
	}
}

func FDLinkType(target string) string {
	switch {
	case strings.HasPrefix(target, "socket:"):
		return "socket"
	case strings.HasPrefix(target, "pipe:"):
		return "pipe"
	case strings.HasPrefix(target, "anon_inode:"):
		return "anon_inode"
	default:
		return "file"
	}
}

func ClassifyPermission(err error) error {
	if errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM) {
		return fmt.Errorf("%w: %w", domain.ErrPermissionDenied, err)
	}
	return err
}
