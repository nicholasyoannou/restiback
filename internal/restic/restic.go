// Package restic runs the restic command and reads its JSON output.
package restic

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/nicholasyoannou/restiback/internal/platform"
	"github.com/nicholasyoannou/restiback/internal/store"
)

// Client runs restic against one storage location.
type Client struct {
	Bin    string
	Global []string // options placed before the command
	Env    []string
}

// Error is a failed restic command. Code is restic's exit code.
type Error struct {
	Code    int
	Message string
}

func (e *Error) Error() string { return e.Message }

// Exit codes with a fixed meaning.
const (
	CodeIncomplete    = 3 // backup saved, but some files could not be read
	CodeNoRepository  = 10
	CodeLocked        = 11
	CodeWrongPassword = 12
)

// Code returns restic's exit code, 0 for success and -1 when restic did not run.
func Code(err error) int {
	if err == nil {
		return 0
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return -1
}

// Message is one line of restic's JSON output. Each command fills only some fields.
type Message struct {
	Type string `json:"message_type"`

	PercentDone  float64  `json:"percent_done"`
	TotalFiles   int64    `json:"total_files"`
	FilesDone    int64    `json:"files_done"`
	TotalBytes   int64    `json:"total_bytes"`
	BytesDone    int64    `json:"bytes_done"`
	CurrentFiles []string `json:"current_files"`

	FilesRestored int64 `json:"files_restored"`
	BytesRestored int64 `json:"bytes_restored"`

	Item  string `json:"item"`
	Error struct {
		Message string `json:"message"`
	} `json:"error"`

	Code    int    `json:"code"`
	Message string `json:"message"`

	FilesNew            int64  `json:"files_new"`
	FilesChanged        int64  `json:"files_changed"`
	TotalFilesProcessed int64  `json:"total_files_processed"`
	TotalBytesProcessed int64  `json:"total_bytes_processed"`
	DataAddedPacked     int64  `json:"data_added_packed"`
	SnapshotID          string `json:"snapshot_id"`

	Path     string `json:"path"`
	Modifier string `json:"modifier"`
}

func (c *Client) command(ctx context.Context, args []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.Bin, append(append([]string{}, c.Global...), args...)...)
	cmd.Env = append(append(os.Environ(), "RESTIC_PROGRESS_FPS=10", "GOGC=20"), c.Env...)
	cmd.WaitDelay = 5 * time.Second
	platform.Background(cmd)
	return cmd
}

// Stream runs restic and passes every JSON line, from both outputs, to each.
func (c *Client) Stream(ctx context.Context, each func(Message), args ...string) error {
	cmd := c.command(ctx, append(args, "--json"))
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	lines := make(chan []byte, 64)
	cmd.Stderr = &lineWriter{send: func(b []byte) { lines <- b }}
	if err := platform.Start(cmd); err != nil {
		return fmt.Errorf("could not start restic: %w", err)
	}
	waited := make(chan error, 1)
	go func() {
		r := bufio.NewReaderSize(out, 1<<16)
		for {
			line, err := r.ReadBytes('\n')
			if len(line) > 0 {
				lines <- line
			}
			if err != nil {
				break
			}
		}
		err := cmd.Wait() // also ends the copying of stderr
		cmd.Stderr.(*lineWriter).flush()
		close(lines)
		waited <- err
	}()
	var failure Error
	var other []string
	for line := range lines {
		var m Message
		if json.Unmarshal(line, &m) != nil || m.Type == "" {
			if s := strings.TrimSpace(string(line)); s != "" && len(other) < 20 {
				other = append(other, s)
			}
			continue
		}
		if m.Type == "exit_error" {
			failure = Error{Code: m.Code, Message: strings.TrimPrefix(m.Message, "Fatal: ")}
		}
		if each != nil {
			each(m)
		}
	}
	return c.failure(ctx, <-waited, failure, strings.Join(other, "\n"))
}

func (c *Client) failure(ctx context.Context, err error, known Error, output string) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return err
	}
	if known.Message == "" {
		known.Message = output
	}
	if known.Message == "" {
		known.Message = fmt.Sprintf("restic stopped with code %d", exit.ExitCode())
	}
	known.Code = exit.ExitCode()
	return &known
}

// lineWriter splits what is written to it into lines.
type lineWriter struct {
	buf  bytes.Buffer
	send func([]byte)
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.buf.Write(p)
	for {
		i := bytes.IndexByte(w.buf.Bytes(), '\n')
		if i < 0 {
			return len(p), nil
		}
		w.send(bytes.Clone(w.buf.Next(i + 1)))
	}
}

func (w *lineWriter) flush() {
	if w.buf.Len() > 0 {
		w.send(bytes.Clone(w.buf.Bytes()))
	}
}

// Output runs restic and decodes the single JSON document it prints.
func (c *Client) Output(ctx context.Context, into any, args ...string) error {
	cmd := c.command(ctx, append(args, "--json"))
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := c.failure(ctx, run(cmd), exitMessage(errOut.Bytes()), errOut.String()); err != nil {
		return err
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(out.Bytes(), into)
}

func run(cmd *exec.Cmd) error {
	if err := platform.Start(cmd); err != nil {
		return err
	}
	return cmd.Wait()
}

func exitMessage(stderr []byte) Error {
	for _, line := range bytes.Split(stderr, []byte("\n")) {
		var m Message
		if json.Unmarshal(line, &m) == nil && m.Type == "exit_error" {
			return Error{Code: m.Code, Message: strings.TrimPrefix(m.Message, "Fatal: ")}
		}
	}
	return Error{}
}

// Pipe runs restic and hands its raw output to read.
func (c *Client) Pipe(ctx context.Context, read func(io.Reader) error, args ...string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := c.command(ctx, args)
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := platform.Start(cmd); err != nil {
		return fmt.Errorf("could not start restic: %w", err)
	}
	if err := read(out); err != nil {
		cancel()
		cmd.Wait()
		return err
	}
	return c.failure(ctx, cmd.Wait(), Error{}, strings.TrimPrefix(strings.TrimSpace(errOut.String()), "Fatal: "))
}

// Lines runs restic and passes on each line it prints for people.
func (c *Client) Lines(ctx context.Context, each func(string), args ...string) error {
	cmd := c.command(ctx, args)
	var last []string
	w := &lineWriter{send: func(b []byte) {
		line := strings.TrimSpace(string(b))
		each(line)
		if last = append(last, line); len(last) > 5 {
			last = last[1:]
		}
	}}
	cmd.Stdout, cmd.Stderr = w, w // the same writer, so lines never mix
	err := run(cmd)
	w.flush()
	return c.failure(ctx, err, Error{}, strings.TrimPrefix(strings.Join(last, "\n"), "Fatal: "))
}

// Snapshot is one saved version.
type Snapshot struct {
	ID      string    `json:"id"`
	Time    time.Time `json:"time"`
	Paths   []string  `json:"paths"`
	Host    string    `json:"hostname"`
	Tags    []string  `json:"tags"`
	Summary struct {
		FilesNew     int64 `json:"files_new"`
		FilesChanged int64 `json:"files_changed"`
		Files        int64 `json:"total_files_processed"`
		Bytes        int64 `json:"total_bytes_processed"`
		BytesAdded   int64 `json:"data_added_packed"`
	} `json:"summary"`
}

// HasTag reports whether the snapshot carries a tag.
func (s Snapshot) HasTag(tag string) bool {
	for _, t := range s.Tags {
		if t == tag {
			return true
		}
	}
	return false
}

// Snapshots lists all versions, oldest first.
func (c *Client) Snapshots(ctx context.Context) ([]Snapshot, error) {
	list := []Snapshot{}
	return list, c.Output(ctx, &list, "snapshots", "--no-lock")
}

// Node is a file or folder inside a snapshot.
type Node struct {
	Name  string    `json:"name"`
	Path  string    `json:"path"`
	Type  string    `json:"type"` // "file", "dir", "symlink"...
	Size  int64     `json:"size"`
	MTime time.Time `json:"mtime"`
}

// List calls each for every item directly inside dir, or at any depth when deep is set.
func (c *Client) List(ctx context.Context, snapshot, dir string, deep bool, each func(Node)) error {
	args := []string{"ls", "--json", "--no-lock"}
	if deep {
		args = append(args, "--recursive")
	}
	return c.Pipe(ctx, func(r io.Reader) error {
		d := json.NewDecoder(r)
		for {
			var line struct {
				Node
				Message string `json:"message_type"`
			}
			if err := d.Decode(&line); err == io.EOF {
				return nil
			} else if err != nil {
				return err
			}
			if line.Message == "node" && line.Path != dir {
				each(line.Node)
			}
		}
	}, append(args, snapshot, dir)...)
}

// Option builds restic's "-o name=value" arguments. Restic reads the value as CSV, so quotes inside need doubling.
func Option(name, value string) []string {
	return []string{"-o", `"` + strings.ReplaceAll(name+"="+value, `"`, `""`) + `"`}
}

// SnapPath turns a path on this PC into the form restic uses inside snapshots.
func SnapPath(local string) string {
	if runtime.GOOS != "windows" {
		return local
	}
	p := strings.ReplaceAll(local, `\`, "/")
	if len(p) >= 2 && p[1] == ':' {
		p = "/" + p[:1] + p[2:]
	}
	return strings.TrimSuffix(p, "/")
}

// LocalPath is the reverse of SnapPath.
func LocalPath(snap string) string {
	if runtime.GOOS != "windows" || len(snap) < 2 || snap[0] != '/' || len(snap) > 2 && snap[2] != '/' {
		return snap // not from a Windows PC
	}
	return filepath.FromSlash(snap[1:2] + ":" + snap[2:])
}

// ToProgress converts a status line.
func (m Message) ToProgress() store.Progress {
	p := store.Progress{Percent: m.PercentDone, BytesDone: m.BytesDone + m.BytesRestored, BytesTotal: m.TotalBytes, FilesDone: m.FilesDone + m.FilesRestored, FilesTotal: m.TotalFiles}
	if len(m.CurrentFiles) > 0 {
		p.Current = LocalPath(m.CurrentFiles[0])
	}
	return p
}
