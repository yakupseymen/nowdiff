package gitmode

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/yakupseymen/nowdiff/internal/core"
)

var ErrNotRepo = errors.New("not a git repository")

type Client struct {
	root     string
	repoRoot string
}

type Head struct {
	SHA     string
	Short   string
	Branch  string
	Subject string
	Time    time.Time
}

type Change struct {
	Path      string // relative to the tool root, slash-separated
	OldPath   string
	Status    core.Status
	Untracked bool
}

func New(root string) (*Client, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	out, err := run(abs, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, ErrNotRepo
	}
	repoRoot := strings.TrimSpace(string(out))
	if repoRoot == "" {
		return nil, ErrNotRepo
	}
	if resolved, err := filepath.EvalSymlinks(repoRoot); err == nil {
		repoRoot = resolved
	}
	return &Client{root: abs, repoRoot: repoRoot}, nil
}

func (c *Client) Root() string     { return c.root }
func (c *Client) RepoRoot() string { return c.repoRoot }

func (c *Client) Head(ctx context.Context) (*Head, error) {
	out, err := c.run(ctx, "show", "-s", "--format=%H%x00%ct%x00%s", "HEAD")
	if err != nil {
		return nil, err
	}
	parts := bytes.SplitN(out, []byte{0}, 3)
	if len(parts) < 3 {
		return nil, fmt.Errorf("unexpected git show output")
	}
	sec, _ := strconv.ParseInt(strings.TrimSpace(string(parts[1])), 10, 64)
	sha := strings.TrimSpace(string(parts[0]))
	short := sha
	if len(short) > 7 {
		short = short[:7]
	}
	return &Head{
		SHA:     sha,
		Short:   short,
		Branch:  c.Branch(ctx),
		Subject: strings.TrimSpace(string(parts[2])),
		Time:    time.Unix(sec, 0),
	}, nil
}

// Branch returns the current branch name, or an empty string for a detached
// HEAD or when branch information is unavailable. It also works on a repository
// without commits, where git HEAD does not resolve yet.
func (c *Client) Branch(ctx context.Context) string {
	out, err := c.run(ctx, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func (c *Client) Status(ctx context.Context) ([]Change, error) {
	out, err := c.run(ctx, "status", "--porcelain", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	prefix, err := filepath.Rel(c.repoRoot, c.root)
	if err != nil {
		return nil, err
	}
	prefix = filepath.ToSlash(prefix)
	if prefix == "." {
		prefix = ""
	}
	var changes []Change
	records := bytes.Split(out, []byte{0})
	for i := 0; i < len(records); i++ {
		rec := records[i]
		if len(rec) == 0 {
			continue
		}
		if len(rec) < 3 {
			continue
		}
		xy := string(rec[:2])
		rest := string(rec[3:])
		if xy == "!!" {
			continue
		}
		oldPath := ""
		status := core.StatusModified
		untracked := false
		switch {
		case xy == "??":
			status = core.StatusAdded
			untracked = true
		case strings.ContainsRune(xy, 'R') || strings.ContainsRune(xy, 'C'):
			status = core.StatusRenamed
			if i+1 < len(records) {
				oldPath = string(records[i+1])
				i++
			}
		case strings.ContainsRune(xy, 'D'):
			status = core.StatusDeleted
		case strings.ContainsRune(xy, 'A'):
			status = core.StatusAdded
		default:
			status = core.StatusModified
		}

		rel, ok := c.underRoot(rest, prefix)
		if !ok {
			continue
		}
		var oldRel string
		if oldPath != "" {
			oldRel, ok = c.underRoot(oldPath, prefix)
			if !ok {
				oldRel = ""
			}
		}
		changes = append(changes, Change{Path: rel, OldPath: oldRel, Status: status, Untracked: untracked})
	}
	return changes, nil
}

func (c *Client) underRoot(repoRel, prefix string) (string, bool) {
	p := filepath.ToSlash(repoRel)
	if prefix == "" {
		return p, true
	}
	if p == prefix {
		return ".", true
	}
	if strings.HasPrefix(p, prefix+"/") {
		return strings.TrimPrefix(p, prefix+"/"), true
	}
	return "", false
}

func (c *Client) RepoRel(rel string) string {
	if rel == "." {
		return ""
	}
	prefix, err := filepath.Rel(c.repoRoot, c.root)
	if err != nil {
		return filepath.ToSlash(rel)
	}
	prefix = filepath.ToSlash(prefix)
	if prefix == "." {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(filepath.Join(prefix, rel))
}

func (c *Client) Show(ctx context.Context, rel string) ([]byte, error) {
	repoRel := c.RepoRel(rel)
	if repoRel == "" {
		return nil, fmt.Errorf("empty path")
	}
	return c.run(ctx, "show", "HEAD:"+repoRel)
}

func (c *Client) ListFiles(ctx context.Context) ([]string, error) {
	out, err := c.run(ctx, "ls-files", "-z", "-co", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	prefix, err := filepath.Rel(c.repoRoot, c.root)
	if err != nil {
		return nil, err
	}
	prefix = filepath.ToSlash(prefix)
	if prefix == "." {
		prefix = ""
	}
	var files []string
	seen := make(map[string]struct{})
	for _, raw := range bytes.Split(out, []byte{0}) {
		if len(raw) == 0 {
			continue
		}
		rel, ok := c.underRoot(string(raw), prefix)
		if !ok || rel == "." {
			continue
		}
		if _, ok := seen[rel]; ok {
			continue
		}
		seen[rel] = struct{}{}
		files = append(files, rel)
	}
	return files, nil
}

func (c *Client) HasHead(ctx context.Context) bool {
	_, err := c.run(ctx, "rev-parse", "--verify", "HEAD")
	return err == nil
}

func (c *Client) run(ctx context.Context, args ...string) ([]byte, error) {
	return runCtx(ctx, c.repoRoot, args...)
}

func run(dir string, args ...string) ([]byte, error) {
	return runCtx(context.Background(), dir, args...)
}

func runCtx(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return stdout.Bytes(), nil
}
