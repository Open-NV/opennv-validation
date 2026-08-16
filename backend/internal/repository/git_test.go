package repository

import (
	"context"
	"errors"
	"github.com/open-nv/opennv-validation/backend/internal/model"
	"github.com/open-nv/opennv-validation/backend/internal/store"
	"os"
	"path/filepath"
	"testing"
)

func TestRepositoryValidation(t *testing.T) {
	service := &Service{Store: store.NewMemory(nil, nil), AllowedHosts: []string{"github.com"}}
	valid := model.Repository{Name: "packs", Kind: "validation", URL: "https://github.com/open-nv/validation-packs.git", Branch: "main"}
	if err := service.Save(context.Background(), valid); err != nil {
		t.Fatal(err)
	}
	bad := []string{"file:///tmp/repo", "git@github.com:open-nv/validation-packs.git", "https://token@example.com/repo.git", "https://example.com/repo", "https://example.com/../repo.git", "https://gitlab.com/open-nv/repo.git"}
	for _, raw := range bad {
		candidate := valid
		candidate.ID = ""
		candidate.URL = raw
		if err := service.Save(context.Background(), candidate); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestRepositoryRejectsUnsafeID(t *testing.T) {
	service := &Service{Store: store.NewMemory(nil, nil), AllowedHosts: []string{"github.com"}}
	repo := model.Repository{ID: "../escape", Name: "packs", Kind: "validation", URL: "https://github.com/open-nv/validation-packs.git", Branch: "main"}
	if err := service.Save(context.Background(), repo); err == nil {
		t.Fatal("expected unsafe repository id rejection")
	}
}

func TestReplaceTreePublishesAndRemovesPreviousSnapshot(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "repo")
	staging := filepath.Join(root, "staging")
	if err := os.MkdirAll(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(staging, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "revision"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staging, "revision"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := replaceTree(target, staging); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(target, "revision"))
	if err != nil || string(raw) != "new" {
		t.Fatalf("published revision=%q err=%v", raw, err)
	}
	if _, err = os.Stat(target + ".previous"); !os.IsNotExist(err) {
		t.Fatal("previous snapshot was not removed")
	}
}

func TestRejectsUnsafeBranch(t *testing.T) {
	service := &Service{Store: store.NewMemory(nil, nil), AllowedHosts: []string{"github.com"}}
	repo := model.Repository{Name: "packs", Kind: "validation", URL: "https://github.com/open-nv/validation-packs.git", Branch: "../main"}
	if err := service.Save(context.Background(), repo); err == nil {
		t.Fatal("expected branch rejection")
	}
}

func TestSyncActivatesStagedRevisionBeforePublishingCache(t *testing.T) {
	ctx := context.Background()
	memory := store.NewMemory(nil, nil)
	cache := t.TempDir()
	repo := model.Repository{ID: "validation-packs", Name: "packs", Kind: "validation", URL: "https://github.com/open-nv/validation-packs.git", Branch: "main"}
	activated := false
	service := &Service{
		Store:        memory,
		CacheRoot:    cache,
		AllowedHosts: []string{"github.com"},
		RunGit:       fakeGitSnapshot(t, "new"),
		Activate: func(_ context.Context, _ model.Repository, root, revision string) error {
			if revision != "0123456789abcdef" {
				t.Fatalf("revision=%q", revision)
			}
			raw, err := os.ReadFile(filepath.Join(root, "snapshot"))
			if err != nil || string(raw) != "new" {
				t.Fatalf("staged snapshot=%q err=%v", raw, err)
			}
			if _, err = os.Stat(filepath.Join(cache, repo.ID)); !os.IsNotExist(err) {
				t.Fatal("cache was published before activation")
			}
			activated = true
			return nil
		},
	}
	if err := service.Save(ctx, repo); err != nil {
		t.Fatal(err)
	}
	synced, err := service.Sync(ctx, repo.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !activated || synced.State != "synced" || synced.Revision != "0123456789abcdef" {
		t.Fatalf("sync result=%#v activated=%v", synced, activated)
	}
	raw, err := os.ReadFile(filepath.Join(cache, repo.ID, "snapshot"))
	if err != nil || string(raw) != "new" {
		t.Fatalf("published snapshot=%q err=%v", raw, err)
	}
}

func TestSyncActivationFailurePreservesPublishedCacheAndRevision(t *testing.T) {
	ctx := context.Background()
	memory := store.NewMemory(nil, nil)
	cache := t.TempDir()
	repo := model.Repository{ID: "outputfsm-packs", Name: "packs", Kind: "outputfsm", URL: "https://github.com/open-nv/outputfsm-packs.git", Branch: "main", Revision: "old-revision", State: "synced"}
	target := filepath.Join(cache, repo.ID)
	if err := os.MkdirAll(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "snapshot"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	service := &Service{
		Store:        memory,
		CacheRoot:    cache,
		AllowedHosts: []string{"github.com"},
		RunGit:       fakeGitSnapshot(t, "new"),
		Activate: func(context.Context, model.Repository, string, string) error {
			return errors.New("candidate rejected")
		},
	}
	if err := service.Save(ctx, repo); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Sync(ctx, repo.ID); err == nil {
		t.Fatal("expected activation failure")
	}
	raw, err := os.ReadFile(filepath.Join(target, "snapshot"))
	if err != nil || string(raw) != "old" {
		t.Fatalf("active cache changed: %q err=%v", raw, err)
	}
	stored := mustRepository(t, memory, repo.ID)
	if stored.State != "error" || stored.Revision != "old-revision" {
		t.Fatalf("stored repository=%#v", stored)
	}
}

func fakeGitSnapshot(t *testing.T, content string) GitRunner {
	t.Helper()
	return func(_ context.Context, dir string, args ...string) (string, error) {
		if len(args) > 0 && args[0] == "clone" {
			target := args[len(args)-1]
			if err := os.MkdirAll(filepath.Join(target, ".git"), 0o700); err != nil {
				return "", err
			}
			if err := os.WriteFile(filepath.Join(target, "snapshot"), []byte(content), 0o600); err != nil {
				return "", err
			}
			return "", nil
		}
		if len(args) == 2 && args[0] == "rev-parse" && args[1] == "HEAD" {
			return "0123456789abcdef\n", nil
		}
		return "", errors.New("unexpected git invocation in " + dir)
	}
}

func mustRepository(t *testing.T, memory *store.Memory, id string) model.Repository {
	t.Helper()
	repositories, err := memory.ListRepositories(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, repository := range repositories {
		if repository.ID == id {
			return repository
		}
	}
	t.Fatalf("repository %s not found", id)
	return model.Repository{}
}
