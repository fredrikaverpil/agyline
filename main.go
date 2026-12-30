// Command agyline renders a minimalistic status line for Google Antigravity CLI.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	runtimedebug "runtime/debug"
	"sync"

	"github.com/fredrikaverpil/agyline/internal/git"
	"github.com/fredrikaverpil/agyline/internal/jsonfile"
	"github.com/fredrikaverpil/agyline/internal/paths"
	"github.com/fredrikaverpil/agyline/internal/pr"
	"github.com/fredrikaverpil/agyline/internal/render"
	"github.com/fredrikaverpil/agyline/internal/status"
	"github.com/fredrikaverpil/agyline/internal/stdin"
	"github.com/fredrikaverpil/agyline/internal/update"
)

// version and commit are set via ldflags by goreleaser.
// When empty, the version falls back to runtime/debug.ReadBuildInfo.
var (
	version string
	commit  string
)

func main() {
	os.Exit(runMain())
}

// buildVersion returns the version string. It prefers the ldflags-injected
// version (set by goreleaser), falling back to runtime/debug.ReadBuildInfo
// (set by go install/run and local builds).
func buildVersion() string {
	v := currentVersion()
	if v == "" {
		v = "(unknown)"
	}
	if commit != "" {
		v += " (" + commit + ")"
	}
	return v
}

// currentVersion returns the bare semver string for the running binary.
func currentVersion() string {
	if version != "" {
		return version
	}
	if info, ok := runtimedebug.ReadBuildInfo(); ok {
		return info.Main.Version
	}
	return ""
}

// config holds CLI configuration.
type config struct {
	showGitBranch   bool
	gitBranchMaxLen int
	showCwd         bool
	cwdMaxLen       int
	showCost        bool
	showEffort      bool
	showTitle       bool
	titleMaxLen     int
	showPR          bool

	debug      bool
	statusFile string
	updateFile string
}

func runMain() int {
	showVersion := flag.Bool("version", false, "print version and exit")
	debugLogFile := paths.CacheFile("debug.log")
	debug := flag.Bool("debug", false, "write warnings and errors to "+debugLogFile)
	showGitBranch := flag.Bool("git-branch", false, "show git branch in the status line")
	gitBranchMaxLen := flag.Int("git-branch-max-len", 30, "max display length for git branch")
	showCwd := flag.Bool("cwd", false, "show working directory name in the status line")
	cwdMaxLen := flag.Int("cwd-max-len", 30, "max display length for working directory name")
	showCost := flag.Bool("cost", false, "show estimated session cost in the status line")
	showEffort := flag.Bool("effort", false, "show model effort level next to the model name")
	showTitle := flag.Bool("title", false, "show conversation title on the second line")
	titleMaxLen := flag.Int("title-max-len", 40, "max display length for conversation title")
	showPR := flag.Bool("pr", false, "show GitHub pull request on the second line")
	statusFile := flag.String("status-file", "", "read status data from file instead of API")
	updateFile := flag.String("update-file", "", "read update data from file instead of API")
	flag.Parse()

	if *showVersion {
		if _, err := fmt.Fprintln(os.Stdout, buildVersion()); err != nil {
			return 1
		}
		return 0
	}

	log.SetPrefix("agyline: ")
	log.SetFlags(log.Ldate | log.Ltime)
	_ = os.MkdirAll(paths.CacheDir(), 0o700)
	if *debug {
		rotateLog(debugLogFile, 1024*1024)
		f, err := os.OpenFile(debugLogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err == nil {
			log.SetOutput(f)
			defer func() { _ = f.Close() }()
		}
	} else {
		log.SetOutput(io.Discard)
	}

	cfg := config{
		debug:           *debug,
		showGitBranch:   *showGitBranch,
		gitBranchMaxLen: *gitBranchMaxLen,
		showCwd:         *showCwd,
		cwdMaxLen:       *cwdMaxLen,
		showCost:        *showCost,
		showEffort:      *showEffort,
		showTitle:       *showTitle,
		titleMaxLen:     *titleMaxLen,
		showPR:          *showPR,
		statusFile:      *statusFile,
		updateFile:      *updateFile,
	}
	if err := run(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "agyline: %v\n", err)
		return 1
	}
	return 0
}

// rotateLog removes path when it exceeds maxBytes. On Unix, unlinking lets
// concurrent O_APPEND writers finish against the old inode; if removal fails
// for a reason other than ErrNotExist (e.g. an open handle on Windows), it
// falls back to truncating in place.
func rotateLog(path string, maxBytes int64) {
	info, err := os.Stat(path)
	if err != nil || info.Size() <= maxBytes {
		return
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		_ = os.Truncate(path, 0)
	}
}

func run(cfg config) error {
	ctx := context.Background()

	data, err := readStdin(cfg)
	if err != nil {
		return err
	}

	branch := resolveBranch(ctx, cfg, data, git.Branch)

	remote := fetchRemoteData(ctx, cfg, data.PlanTier, data.Cwd, branch)
	quota5h, quotaWeekly := data.ActiveQuota()

	output := render.Build(render.Params{
		PlanLabel:         data.PlanLabel(),
		Model:             data.ModelName(cfg.showEffort),
		Mode:              data.CycleMode,
		ContextUsedPct:    data.ContextPct(),
		ContextWindowSize: data.ContextWindow.ContextWindowSize,
		CompactWindow:     data.CompactWindow(),
		Exceeds200kTokens: data.Exceeds200k(),
		CacheMiss:         data.CacheMiss(),
		Quota5h:           quota5h,
		QuotaWeekly:       quotaWeekly,
		Status:            remote.status,
		Update:            remote.update,
		PR:                remote.pr,
		ShowCwd:           cfg.showCwd,
		Cwd:               data.Cwd,
		CwdMaxLen:         cfg.cwdMaxLen,
		ShowBranch:        cfg.showGitBranch,
		Branch:            branch,
		BranchMaxLen:      cfg.gitBranchMaxLen,
		ShowCost:          cfg.showCost,
		CostUSD:           data.CostUSD(),
		ShowTitle:         cfg.showTitle,
		Title:             data.ConversationTitle,
		TitleMaxLen:       cfg.titleMaxLen,
	})

	_, err = fmt.Fprintln(os.Stdout, output)
	return err
}

// resolveBranch looks up the current git branch when needed and stdin VCS
// metadata indicates a git repository.
func resolveBranch(
	ctx context.Context,
	cfg config,
	data stdin.Data,
	lookup func(context.Context, string) string,
) string {
	if (!cfg.showGitBranch && !cfg.showPR) || data.Cwd == "" || !data.IsGitRepo() {
		return ""
	}
	return lookup(ctx, data.Cwd)
}

// readStdin reads and parses the stdin JSON payload.
func readStdin(cfg config) (stdin.Data, error) {
	input, err := io.ReadAll(os.Stdin)
	if err != nil {
		return stdin.Data{}, fmt.Errorf("read stdin: %w", err)
	}
	if cfg.debug {
		jsonfile.WriteBytes(paths.CacheFile("stdin.json"), input)
	}
	data, err := stdin.Parse(input)
	if err != nil {
		return stdin.Data{}, fmt.Errorf("parse stdin: %w", err)
	}
	return data, nil
}

// remoteData holds responses from concurrent API calls.
type remoteData struct {
	status *status.Response
	update *update.Response
	pr     *pr.Response
}

// fetchRemoteData fetches service status, update metadata, and PR info concurrently.
func fetchRemoteData(ctx context.Context, cfg config, planTier, cwd, branch string) remoteData {
	var rd remoteData
	var wg sync.WaitGroup

	if cfg.statusFile != "" {
		resp, err := status.ReadResponse(cfg.statusFile)
		if err != nil {
			log.Printf("status: read file: %v", err)
		}
		rd.status = resp
	} else {
		status.FetchAsync(ctx, planTier, paths.CacheFile("status.json"), &wg, &rd.status)
	}

	if cfg.updateFile != "" {
		resp, err := update.ReadResponse(cfg.updateFile)
		if err != nil {
			log.Printf("update: read file: %v", err)
		}
		rd.update = resp
	} else {
		update.FetchAsync(ctx, currentVersion(), paths.CacheFile("update.json"), &wg, &rd.update)
	}

	if cfg.showPR {
		pr.FetchAsync(ctx, cwd, branch, paths.CacheFile(pr.CacheKey(cwd, branch)), &wg, &rd.pr)
	}

	wg.Wait()
	return rd
}
