package repository

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/open-nv/opennv-validation/backend/internal/model"
	"github.com/open-nv/opennv-validation/backend/internal/store"
)

var branchPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$`)
var repositoryIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// Activate validates and publishes a checked-out repository snapshot. The
// callback runs against an isolated staging tree before the repository is
// recorded as synced or exposed through the cache path.
type Activate func(ctx context.Context, repo model.Repository, root, revision string) error
type GitRunner func(ctx context.Context, dir string, args ...string) (string, error)

type Service struct {
	Store        store.Store
	CacheRoot    string
	AllowedHosts []string
	MaxFiles     int
	MaxBytes     int64
	Activate     Activate
	RunGit       GitRunner
	mu           sync.Mutex
}

func (s *Service) Save(ctx context.Context, repo model.Repository) error {
	if repo.ID == "" {
		repo.ID = "repo-" + fmt.Sprintf("%x", time.Now().UnixNano())
	}
	if !repositoryIDPattern.MatchString(repo.ID) {
		return fmt.Errorf("repository id must contain only letters, numbers, dots, underscores, or hyphens")
	}
	if repo.Name == "" {
		return fmt.Errorf("repository name is required")
	}
	if repo.Kind != "validation" && repo.Kind != "outputfsm" && repo.Kind != "inventory" {
		return fmt.Errorf("repository kind must be validation, outputfsm, or inventory")
	}
	if repo.Branch == "" {
		repo.Branch = "main"
	}
	if !branchPattern.MatchString(repo.Branch) || strings.Contains(repo.Branch, "..") {
		return fmt.Errorf("invalid branch name")
	}
	if err := s.validateURL(repo.URL); err != nil {
		return err
	}
	if repo.CreatedAt.IsZero() {
		repo.CreatedAt = time.Now().UTC()
	}
	if repo.State == "" {
		repo.State = "configured"
	}
	return s.Store.SaveRepository(ctx, repo)
}

func (s *Service) Sync(ctx context.Context, id string) (model.Repository, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	repos, err := s.Store.ListRepositories(ctx)
	if err != nil {
		return model.Repository{}, err
	}
	var repo *model.Repository
	for i := range repos {
		if repos[i].ID == id {
			repo = &repos[i]
			break
		}
	}
	if repo == nil {
		return model.Repository{}, store.ErrNotFound
	}
	if err = s.validateURL(repo.URL); err != nil {
		return s.fail(ctx, *repo, err)
	}
	root := s.CacheRoot
	if root == "" {
		root = filepath.Join(os.TempDir(), "opennv-repositories")
	}
	if err = os.MkdirAll(root, 0o700); err != nil {
		return *repo, err
	}
	target := filepath.Join(root, repo.ID)
	if filepath.Dir(target) != filepath.Clean(root) {
		return *repo, fmt.Errorf("unsafe repository cache path")
	}
	syncCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	staging, err := os.MkdirTemp(root, "."+repo.ID+"-partial-")
	if err != nil {
		return s.fail(ctx, *repo, err)
	}
	defer os.RemoveAll(staging)
	if _, err = s.runGit(syncCtx, root, "clone", "--filter=blob:none", "--depth=1", "--branch", repo.Branch, "--", repo.URL, staging); err != nil {
		return s.fail(ctx, *repo, err)
	}
	if err = s.validateTree(staging); err != nil {
		return s.fail(ctx, *repo, err)
	}
	revision, err := s.runGit(syncCtx, staging, "rev-parse", "HEAD")
	if err != nil {
		return s.fail(ctx, *repo, err)
	}
	revision = strings.TrimSpace(revision)
	if s.Activate != nil {
		if err = s.Activate(syncCtx, *repo, staging, revision); err != nil {
			return s.fail(ctx, *repo, fmt.Errorf("activate revision %s: %w", revision, err))
		}
	}
	if err = replaceTree(target, staging); err != nil {
		return s.fail(ctx, *repo, err)
	}
	now := time.Now().UTC()
	repo.Revision = revision
	repo.State = "synced"
	repo.LastSync = &now
	if err = s.Store.SaveRepository(ctx, *repo); err != nil {
		return *repo, err
	}
	return *repo, nil
}

func (s *Service) runGit(ctx context.Context, dir string, args ...string) (string, error) {
	if s.RunGit != nil {
		return s.RunGit(ctx, dir, args...)
	}
	return git(ctx, dir, args...)
}

func replaceTree(target, staging string) error {
	backup := target + ".previous"
	if err := os.RemoveAll(backup); err != nil {
		return fmt.Errorf("remove stale repository backup: %w", err)
	}
	hadTarget := false
	if _, err := os.Stat(target); err == nil {
		hadTarget = true
		if err = os.Rename(target, backup); err != nil {
			return fmt.Errorf("preserve current repository snapshot: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect current repository snapshot: %w", err)
	}
	if err := os.Rename(staging, target); err != nil {
		if hadTarget {
			_ = os.Rename(backup, target)
		}
		return fmt.Errorf("publish repository snapshot: %w", err)
	}
	if hadTarget {
		if err := os.RemoveAll(backup); err != nil {
			return fmt.Errorf("remove previous repository snapshot: %w", err)
		}
	}
	return nil
}

func (s *Service) fail(ctx context.Context, repo model.Repository, err error) (model.Repository, error) {
	repo.State = "error"
	_ = s.Store.SaveRepository(ctx, repo)
	return repo, err
}
func git(ctx context.Context, dir string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, "git", args...)
	command.Dir = dir
	command.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_ALLOW_PROTOCOL=https", "GIT_PROTOCOL_FROM_USER=0", "GIT_LFS_SKIP_SMUDGE=1")
	output, err := command.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s failed: %s", args[0], sanitize(string(output)))
	}
	return string(output), nil
}
func (s *Service) validateURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" {
		return fmt.Errorf("repository URL must use HTTPS")
	}
	if parsed.User != nil {
		return fmt.Errorf("repository URL must not contain credentials")
	}
	if strings.Contains(parsed.Path, "..") || !strings.HasSuffix(parsed.Path, ".git") {
		return fmt.Errorf("repository URL must end in .git")
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	for _, allowed := range s.AllowedHosts {
		if host == strings.ToLower(strings.TrimSuffix(strings.TrimSpace(allowed), ".")) {
			return nil
		}
	}
	return fmt.Errorf("repository host is not in OPENNV_REPOSITORY_ALLOWED_HOSTS")
}

func (s *Service) validateTree(root string) error {
	maxFiles := s.MaxFiles
	if maxFiles <= 0 {
		maxFiles = 50000
	}
	maxBytes := s.MaxBytes
	if maxBytes <= 0 {
		maxBytes = 512 << 20
	}
	files := 0
	var bytes int64
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("repository contains forbidden symlink: %s", strings.TrimPrefix(path, root))
		}
		if entry.IsDir() || strings.Contains(path, string(filepath.Separator)+".git"+string(filepath.Separator)) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		files++
		bytes += info.Size()
		if files > maxFiles || bytes > maxBytes {
			return fmt.Errorf("repository exceeds unpacked safety limit (%d files, %d bytes)", maxFiles, maxBytes)
		}
		return nil
	})
}
func sanitize(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 512 {
		value = value[:512]
	}
	return value
}
