package plain

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/yakupseymen/nowdiff/internal/core"
	"github.com/yakupseymen/nowdiff/internal/engine"
	"github.com/yakupseymen/nowdiff/internal/sanitize"
)

// Options controls the non-TUI renderer.
type Options struct {
	// Color enables ANSI colors in tree and log output.
	Color bool
	// JSON switches the output to newline-delimited JSON.
	JSON bool
	// Once renders a single snapshot and exits.
	Once bool
	// Live redraws the tree in place. It is only used for terminals.
	Live bool
	// All renders every known file, not just changed files.
	All bool
}

// Run renders the session until ctx is cancelled. In Once mode it returns
// after the first snapshot.
func Run(ctx context.Context, sess *engine.Session, out io.Writer, opts Options) error {
	bw := bufio.NewWriter(out)
	defer bw.Flush()

	if opts.JSON {
		if opts.Once {
			return runJSONOnce(sess, bw)
		}
		return runJSON(ctx, sess, bw)
	}
	if opts.Once {
		v := sess.View()
		writeSnapshot(bw, sess, v, opts)
		return bw.Flush()
	}
	if opts.Live {
		return runLive(ctx, sess, bw, opts)
	}
	return runStream(ctx, sess, bw, opts)
}

func runLive(ctx context.Context, sess *engine.Session, w *bufio.Writer, opts Options) error {
	first := true
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-sess.Updates():
			v := sess.View()
			if !first {
				fmt.Fprint(w, "\x1b[H\x1b[2J")
			}
			first = false
			writeSnapshot(w, sess, v, opts)
			if err := w.Flush(); err != nil {
				return err
			}
		}
	}
}

func runStream(ctx context.Context, sess *engine.Session, w *bufio.Writer, opts Options) error {
	sent := 0
	writeInitial := func() error {
		v := sess.View()
		if v.Err != "" {
			fmt.Fprintf(w, "error: %s\n", sanitize.Text(v.Err))
		}
		if opts.All || len(v.Changes) > 0 {
			for _, c := range v.Changes {
				fmt.Fprintln(w, formatChange(c, opts.Color))
			}
		}
		sent = len(v.Events)
		return w.Flush()
	}
	if err := writeInitial(); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-sess.Updates():
			v := sess.View()
			if len(v.Events) < sent {
				sent = 0
			}
			for _, ev := range v.Events[sent:] {
				fmt.Fprintln(w, formatEvent(ev, opts.Color))
			}
			sent = len(v.Events)
			if err := w.Flush(); err != nil {
				return err
			}
		}
	}
}

type jsonFile struct {
	Path    string `json:"path"`
	OldPath string `json:"old_path,omitempty"`
	Status  string `json:"status"`
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
	Binary  bool   `json:"binary,omitempty"`
	Size    int64  `json:"size"`
	OldSize int64  `json:"old_size,omitempty"`
	Note    string `json:"note,omitempty"`
}

type jsonEvent struct {
	Type    string     `json:"type"`
	Time    string     `json:"time,omitempty"`
	Root    string     `json:"root,omitempty"`
	Branch  string     `json:"branch,omitempty"`
	Label   string     `json:"baseline,omitempty"`
	Stats   *jsonStats `json:"stats,omitempty"`
	Files   []jsonFile `json:"files,omitempty"`
	File    *jsonFile  `json:"file,omitempty"`
	Message string     `json:"message,omitempty"`
}

type jsonStats struct {
	Files        int `json:"files"`
	Modified     int `json:"modified"`
	Added        int `json:"added"`
	Deleted      int `json:"deleted"`
	Renamed      int `json:"renamed"`
	LinesAdded   int `json:"lines_added"`
	LinesDeleted int `json:"lines_deleted"`
}

func runJSON(ctx context.Context, sess *engine.Session, w *bufio.Writer) error {
	enc := json.NewEncoder(w)
	sent := 0
	for {
		v := sess.View()
		if err := enc.Encode(snapshotEvent(v)); err != nil {
			return err
		}
		sent = len(v.Events)
		break
	}
	if err := w.Flush(); err != nil {
		return err
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-sess.Updates():
			v := sess.View()
			if v.Err != "" {
				if err := enc.Encode(jsonEvent{Type: "error", Message: v.Err}); err != nil {
					return err
				}
			}
			if len(v.Events) < sent {
				sent = 0
			}
			for _, e := range v.Events[sent:] {
				je := jsonEvent{Type: "change", Time: e.Time.Format(time.RFC3339)}
				jf := jsonFile{Path: e.Path, OldPath: e.OldPath, Status: e.Status.String(), Added: e.Added, Deleted: e.Deleted, Size: e.Size, Note: e.Note}
				je.File = &jf
				if err := enc.Encode(je); err != nil {
					return err
				}
			}
			sent = len(v.Events)
			if err := w.Flush(); err != nil {
				return err
			}
		}
	}
}

func toJSONFile(c core.Change) jsonFile {
	return jsonFile{
		Path:    c.Path,
		OldPath: c.OldPath,
		Status:  c.Status.String(),
		Added:   c.Added,
		Deleted: c.Deleted,
		Binary:  c.Binary,
		Size:    c.Size,
		OldSize: c.OldSize,
		Note:    c.Note,
	}
}

func snapshotEvent(v engine.View) jsonEvent {
	ev := jsonEvent{Type: "snapshot", Root: v.Root, Branch: v.Branch, Label: v.BaselineLabel}
	st := jsonStats{
		Files:        v.Stats.Files,
		Modified:     v.Stats.Modified,
		Added:        v.Stats.Added,
		Deleted:      v.Stats.Deleted,
		Renamed:      v.Stats.Renamed,
		LinesAdded:   v.Stats.LinesAdded,
		LinesDeleted: v.Stats.LinesDeleted,
	}
	ev.Stats = &st
	for _, c := range v.Changes {
		ev.Files = append(ev.Files, toJSONFile(c))
	}
	return ev
}

func runJSONOnce(sess *engine.Session, w *bufio.Writer) error {
	enc := json.NewEncoder(w)
	if err := enc.Encode(snapshotEvent(sess.View())); err != nil {
		return err
	}
	return w.Flush()
}

func writeSnapshot(w io.Writer, sess *engine.Session, v engine.View, opts Options) {
	label := v.BaselineLabel
	if label == "" {
		label = "starting"
	}
	branch := ""
	if v.Branch != "" {
		branch = " [" + sanitize.Text(v.Branch) + "]"
	}
	header := fmt.Sprintf("nowdiff  %s%s  (%s)", sanitize.Text(v.Root), branch, sanitize.Text(label))
	fmt.Fprintln(w, style(opts.Color, "1", header))
	if v.Scanning {
		fmt.Fprintln(w, style(opts.Color, "2", "scanning…"))
	}
	if v.Err != "" {
		fmt.Fprintln(w, style(opts.Color, "31", "error: "+sanitize.Text(v.Err)))
	}
	if len(v.Changes) == 0 && !opts.All {
		fmt.Fprintln(w, style(opts.Color, "2", "no changes yet"))
	} else {
		var paths []string
		if opts.All {
			paths = sess.AllPaths()
		}
		root := BuildTreeAll(v.Changes, paths)
		for _, line := range RenderTree(root, opts.Color) {
			fmt.Fprintln(w, line)
		}
	}
	for _, warning := range v.Warnings {
		fmt.Fprintln(w, style(opts.Color, "2", "warning: "+sanitize.Text(warning)))
	}
	fmt.Fprintln(w, style(opts.Color, "2", summary(v)))
}

func summary(v engine.View) string {
	st := v.Stats
	parts := []string{
		fmt.Sprintf("%d file(s)", st.Files),
		fmt.Sprintf("M%d A%d D%d R%d", st.Modified, st.Added, st.Deleted, st.Renamed),
		fmt.Sprintf("+%d -%d", st.LinesAdded, st.LinesDeleted),
	}
	if v.WatchMode != core.WatchModeStarting {
		parts = append(parts, v.WatchMode.String())
	}
	return strings.Join(parts, "  ")
}

func formatChange(c core.Change, color bool) string {
	status := style(color, "1;"+statusCode(c.Status), c.Status.String())
	line := status + " " + sanitize.Text(c.Path)
	if c.Status == core.StatusRenamed && c.OldPath != "" {
		line += " (from " + sanitize.Text(c.OldPath) + ")"
	}
	if c.Binary {
		line += "  bin"
	} else if c.StatsKnown {
		line += fmt.Sprintf("  %s %s",
			style(color, "32", fmt.Sprintf("+%d", c.Added)),
			style(color, "31", fmt.Sprintf("-%d", c.Deleted)))
	}
	return line
}

func formatEvent(ev core.Event, color bool) string {
	when := ""
	if !ev.Time.IsZero() {
		when = ev.Time.Format("15:04:05") + " "
	}
	status := style(color, "1;"+statusCode(ev.Status), ev.Status.String())
	line := when + status + " " + sanitize.Text(ev.Path)
	if ev.OldPath != "" {
		line += " (from " + sanitize.Text(ev.OldPath) + ")"
	}
	if ev.Note != "" {
		line += "  [" + sanitize.Text(ev.Note) + "]"
	}
	if ev.Added != 0 || ev.Deleted != 0 {
		line += fmt.Sprintf("  %s %s",
			style(color, "32", fmt.Sprintf("+%d", ev.Added)),
			style(color, "31", fmt.Sprintf("-%d", ev.Deleted)))
	}
	return line
}
