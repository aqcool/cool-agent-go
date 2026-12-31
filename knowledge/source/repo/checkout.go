// Package repo provides repository-based knowledge source implementation.
// 提供基于代码仓库的知识源。
package repo

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Repository describes one repository input and its version/scope configuration.
// 描述单个仓库输入及其版本和范围配置。
type Repository struct {
	URL      string `desc:"仓库地址"`
	Dir      string `desc:"本地目录"`
	Branch   string `desc:"仓库分支"`
	Tag      string `desc:"仓库标签"`
	Commit   string `desc:"提交标识"`
	Subdir   string `desc:"仓库子目录"`
	RepoName string `desc:"仓库名称"`
}

type checkoutTargetKind string

const (
	checkoutTargetDefault checkoutTargetKind = "default"
	checkoutTargetBranch  checkoutTargetKind = "branch"
	checkoutTargetTag     checkoutTargetKind = "tag"
	checkoutTargetCommit  checkoutTargetKind = "commit"
)

func resolveCheckoutTarget(repository Repository) (checkoutTargetKind, string) {
	switch {
	case repository.Commit != "":
		return checkoutTargetCommit, repository.Commit
	case repository.Tag != "":
		return checkoutTargetTag, repository.Tag
	case repository.Branch != "":
		return checkoutTargetBranch, repository.Branch
	default:
		return checkoutTargetDefault, ""
	}
}

// checkoutRemote transfers ownership of the temporary checkout to the caller on success.
func checkoutRemote(ctx context.Context, repository Repository) (string, string, error) {
	tmpDir, err := os.MkdirTemp("", "cool-agent-go-repo-*")
	if err != nil {
		return "", "", fmt.Errorf("failed to create temp dir: %w", err)
	}
	target, err := cloneRemoteRepository(ctx, repository, tmpDir)
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", "", err
	}
	return tmpDir, target, nil
}

func cloneRemoteRepository(ctx context.Context, repository Repository, tmpDir string) (string, error) {
	kind, target := resolveCheckoutTarget(repository)
	switch kind {
	case checkoutTargetDefault:
		if err := runGit(ctx, "", "clone", "--depth", "1", repository.URL, tmpDir); err != nil {
			return "", fmt.Errorf("failed to clone repo: %w", err)
		}
	case checkoutTargetBranch, checkoutTargetTag:
		if err := runGit(ctx, "", "clone", "--depth", "1", "--branch", target, repository.URL, tmpDir); err != nil {
			return "", fmt.Errorf("failed to clone repo at %s %q: %w", kind, target, err)
		}
	case checkoutTargetCommit:
		if err := runGit(ctx, "", "clone", repository.URL, tmpDir); err != nil {
			return "", fmt.Errorf("failed to clone repo before checking out commit %q: %w", target, err)
		}
		if err := runGit(ctx, tmpDir, "checkout", target); err != nil {
			return "", fmt.Errorf("failed to checkout commit %q: %w", target, err)
		}
	default:
		return "", fmt.Errorf("unsupported checkout target kind: %s", kind)
	}
	return target, nil
}

func runGit(ctx context.Context, dir string, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %s failed: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return nil
}
