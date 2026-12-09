package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/yakupseymen/nowdiff/internal/config"
	"github.com/yakupseymen/nowdiff/internal/core"
	"github.com/yakupseymen/nowdiff/internal/engine"
	"github.com/yakupseymen/nowdiff/internal/gitmode"
	"github.com/yakupseymen/nowdiff/internal/plain"
	"github.com/yakupseymen/nowdiff/internal/tui"
	"github.com/yakupseymen/nowdiff/internal/version"
)

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			*s = append(*s, part)
		}
	}
	return nil
}

type byteSize int64

func (b *byteSize) String() string { return strconv.FormatInt(int64(*b), 10) }
func (b *byteSize) Set(v string) error {
	n, err := ParseSize(v)
	if err != nil {
		return err
	}
	*b = byteSize(n)
	return nil
}

// ParseSize parses values such as 512, 2K, 4MiB, or 1GB.
func ParseSize(v string) (int64, error) {
	s := strings.TrimSpace(strings.ToUpper(v))
	if s == "" {
		return 0, errors.New("empty size")
	}
	mult := int64(1)
	switch {
	case strings.HasSuffix(s, "KIB"):
		mult, s = 1<<10, strings.TrimSuffix(s, "KIB")
	case strings.HasSuffix(s, "MIB"):
		mult, s = 1<<20, strings.TrimSuffix(s, "MIB")
	case strings.HasSuffix(s, "GIB"):
		mult, s = 1<<30, strings.TrimSuffix(s, "GIB")
	case strings.HasSuffix(s, "KB"):
		mult, s = 1000, strings.TrimSuffix(s, "KB")
	case strings.HasSuffix(s, "MB"):
		mult, s = 1000*1000, strings.TrimSuffix(s, "MB")
	case strings.HasSuffix(s, "GB"):
		mult, s = 1000*1000*1000, strings.TrimSuffix(s, "GB")
	case strings.HasSuffix(s, "K"):
		mult, s = 1<<10, strings.TrimSuffix(s, "K")
	case strings.HasSuffix(s, "M"):
		mult, s = 1<<20, strings.TrimSuffix(s, "M")
	case strings.HasSuffix(s, "G"):
		mult, s = 1<<30, strings.TrimSuffix(s, "G")
	case strings.HasSuffix(s, "B"):
		s = strings.TrimSuffix(s, "B")
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("invalid size %q", v)
	}
	return int64(n * float64(mult)), nil
}

// Main runs the command line interface and returns a process exit code.
func Main(args []string) int {
	fs := flag.NewFlagSet("nowdiff", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	var (
		gitMode          = fs.Bool("git", false, "compare against git HEAD instead of the session start")
		sinceStart       = fs.Bool("since-start", true, "compare against a snapshot taken at startup (default)")
		plainOut         = fs.Bool("plain", false, "plain output instead of the interactive TUI")
		jsonOut          = fs.Bool("json", false, "newline-delimited JSON output (implies --plain)")
		once             = fs.Bool("once", false, "render one snapshot and exit (implies --plain)")
		allFiles         = fs.Bool("all", false, "include unchanged files in the tree")
		noColor          = fs.Bool("no-color", false, "disable colors")
		noDefaultIgnores = fs.Bool("no-default-ignores", false, "do not skip .git, node_modules, vendor, and cache directories")
		noCache          = fs.Bool("no-cache", false, "do not cache baseline file contents")
		keepCache        = fs.Bool("keep-cache", false, "keep the session cache on exit")
		cacheDir         = fs.String("cache-dir", "", "base directory for the content cache")
		noWatch          = fs.Bool("no-watch", false, "do not watch for changes (scan once)")
		forcePoll        = fs.Bool("poll", false, "poll instead of using fsnotify")
		pollInterval     = fs.Duration("poll-interval", time.Second, "polling interval")
		themeName        = fs.String("theme", "", "color theme (default, midnight, nord, gruvbox, solarized)")
		compactView      = fs.Bool("compact", false, "start in compact view")
		debounce         = fs.Duration("debounce", 180*time.Millisecond, "filesystem event debounce")
		maxContent       = byteSize(2 << 20)
		maxHash          = byteSize(64 << 20)
		maxCache         = byteSize(2 << 30)
		maxDiffBytes     = byteSize(8 << 20)
		maxDiffLines     = fs.Int("max-diff-lines", 20000, "maximum lines to diff per file")
		showVersion      = fs.Bool("version", false, "print version and exit")
	)
	var ignores stringList
	fs.Var(&ignores, "ignore", "additional ignore pattern (repeatable, comma-separated)")
	fs.Var(&maxContent, "max-content-size", "maximum file size cached in memory or on disk")
	fs.Var(&maxHash, "max-hash-size", "maximum file size to hash")
	fs.Var(&maxCache, "cache-max-size", "maximum total size of the content cache")
	fs.Var(&maxDiffBytes, "max-diff-bytes", "maximum total bytes diffed per file")

	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "nowdiff — see what changed while you work")
		fmt.Fprintln(fs.Output())
		fmt.Fprintln(fs.Output(), "Usage:")
		fmt.Fprintln(fs.Output(), "  nowdiff [flags] [path]")
		fmt.Fprintln(fs.Output())
		fmt.Fprintln(fs.Output(), "Flags:")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *showVersion {
		fmt.Fprintln(os.Stdout, version.String())
		return 0
	}
	if fs.NArg() > 1 {
		fmt.Fprintf(os.Stderr, "nowdiff: unexpected argument %q\n", fs.Arg(1))
		return 2
	}
	root := "."
	if fs.NArg() == 1 {
		root = fs.Arg(0)
	}

	setFlags := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })

	settings, cfgErr := config.Load()
	if cfgErr != nil {
		fmt.Fprintf(os.Stderr, "nowdiff: ignoring settings: %v\n", cfgErr)
	}
	settings = settings.Normalize()

	git := *gitMode
	if !setFlags["git"] && !setFlags["since-start"] {
		git = settings.GitMode
	}
	if setFlags["since-start"] && !*sinceStart {
		git = true
	}
	if !*sinceStart && !git {
		fmt.Fprintln(os.Stderr, "nowdiff: --since-start=false requires --git")
		return 2
	}
	gitExplicit := (setFlags["git"] && *gitMode) || (setFlags["since-start"] && !*sinceStart)
	if git && !gitExplicit {
		if _, err := gitmode.New(root); err != nil {
			fmt.Fprintln(os.Stderr, "nowdiff: saved git baseline is unavailable here, using since start")
			git = false
		}
	}

	noWatchMode := *noWatch
	pollMode := *forcePoll
	if !setFlags["no-watch"] && !setFlags["poll"] {
		switch core.WatchPreference(settings.Watch) {
		case core.WatchOff:
			noWatchMode = true
		case core.WatchPolling:
			pollMode = true
		}
	}

	interval := *pollInterval
	if !setFlags["poll-interval"] {
		interval = settings.PollDuration()
	}

	theme := *themeName
	if !setFlags["theme"] {
		theme = settings.Theme
		settings.Theme = theme
	}
	compact := *compactView || settings.Compact
	if setFlags["compact"] {
		compact = *compactView
	}
	settings.Compact = compact

	showAll := *allFiles
	if !setFlags["all"] {
		showAll = settings.ShowAll
	}

	settings.GitMode = git
	settings.ShowAll = showAll
	settings.PollInterval = interval.String()
	switch {
	case noWatchMode:
		settings.Watch = string(core.WatchOff)
	case pollMode:
		settings.Watch = string(core.WatchPolling)
	default:
		settings.Watch = string(core.WatchFSNotify)
	}

	opts := core.DefaultOptions()
	opts.Root = root
	opts.GitMode = git
	opts.IgnorePatterns = ignores
	opts.NoDefaultIgnores = *noDefaultIgnores
	opts.NoContentCache = *noCache
	opts.KeepCache = *keepCache
	opts.NoWatch = noWatchMode
	opts.Poll = pollMode
	opts.PollInterval = interval
	opts.Debounce = *debounce
	opts.MaxContentSize = int64(maxContent)
	opts.MaxHashSize = int64(maxHash)
	opts.CacheMaxSize = int64(maxCache)
	opts.CacheDir = *cacheDir
	opts.MaxDiffBytes = int64(maxDiffBytes)
	opts.MaxDiffLines = *maxDiffLines

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	sess, err := engine.New(opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nowdiff: %v\n", err)
		return 1
	}
	defer sess.Close()

	if *jsonOut || *once || *plainOut {
		return runPlain(ctx, sess, plain.Options{
			Color: colorEnabled(*noColor),
			JSON:  *jsonOut,
			Once:  *once,
			Live:  *plainOut && !*jsonOut && !*once && stdoutTTY(),
			All:   showAll,
		})
	}

	if !stdoutTTY() {
		return runPlain(ctx, sess, plain.Options{
			Color: colorEnabled(*noColor),
			Live:  false,
			All:   showAll,
		})
	}

	newSession := func(o core.Options) (*engine.Session, error) {
		return engine.New(o)
	}
	return runTUI(ctx, sess, tui.Options{
		All:          showAll,
		Color:        colorEnabled(*noColor),
		Base:         opts,
		Settings:     settings,
		SaveSettings: config.Save,
		NewSession:   newSession,
	})
}

func runPlain(ctx context.Context, sess *engine.Session, opts plain.Options) int {
	if err := sess.Start(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "nowdiff: %v\n", err)
		return 1
	}
	if err := plain.Run(ctx, sess, os.Stdout, opts); err != nil &&
		!errors.Is(err, context.Canceled) {
		fmt.Fprintf(os.Stderr, "nowdiff: %v\n", err)
		return 1
	}
	return 0
}

func runTUI(ctx context.Context, sess *engine.Session, opts tui.Options) int {
	if err := sess.Start(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "nowdiff: %v\n", err)
		return 1
	}
	if err := tui.Run(ctx, sess, opts); err != nil &&
		!errors.Is(err, context.Canceled) {
		fmt.Fprintf(os.Stderr, "nowdiff: %v\n", err)
		return 1
	}
	return 0
}

func stdoutTTY() bool {
	return term.IsTerminal(int(os.Stdout.Fd()))
}

func colorEnabled(noColor bool) bool {
	if noColor {
		return false
	}
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	return stdoutTTY()
}
