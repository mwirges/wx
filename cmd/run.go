package cmd

import (
	"bytes"
	"context"
	"io"
	"os"
	"sync"

	"github.com/urfave/cli/v2"
	"golang.org/x/term"
)

// captureGate is one token used only for legacy os.Stdout capture (non-JSON
// commands or TestCaptureBody). JSON calls write to a per-call bytes.Buffer
// via app.Writer and run concurrently without acquiring captureGate.
var captureGate = make(chan struct{}, 1)

func init() {
	captureGate <- struct{}{}
}

var (
	testCaptureMu sync.RWMutex
	// TestCaptureBody, when set via SetTestCaptureBody, replaces the CLI while
	// the capture gate and the stdout pipe are held. Production leaves it nil.
	TestCaptureBody func(ctx context.Context) error
)

// SetTestCaptureBody safely sets TestCaptureBody and returns a restore func.
func SetTestCaptureBody(fn func(ctx context.Context) error) func() {
	testCaptureMu.Lock()
	prev := TestCaptureBody
	TestCaptureBody = fn
	testCaptureMu.Unlock()
	return func() {
		testCaptureMu.Lock()
		TestCaptureBody = prev
		testCaptureMu.Unlock()
	}
}

func getTestCaptureBody() func(ctx context.Context) error {
	testCaptureMu.RLock()
	fn := TestCaptureBody
	testCaptureMu.RUnlock()
	return fn
}

func commandWriter(c *cli.Context) io.Writer {
	if c != nil && c.App != nil && c.App.Writer != nil {
		return c.App.Writer
	}
	return os.Stdout
}

func writerIsTTY(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok || f == nil {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}

func hasJSONArg(args []string) bool {
	for _, a := range args {
		switch a {
		case "--json", "-j", "--json=true", "-j=true":
			return true
		}
	}
	return false
}

// RunCaptured runs the wx CLI with args (argv[0] is the program name) and
// returns everything the command wrote to stdout. The process does not exit.
// ctx cancels the command when the caller sets a deadline.
//
// JSON commands write directly into a per-call buffer via app.Writer without
// touching process-wide os.Stdout, allowing concurrent WxRunJSON calls.
func RunCaptured(ctx context.Context, args []string) (stdout string, err error) {
	if ctx == nil {
		ctx = context.Background()
	}

	captureBody := getTestCaptureBody()
	if captureBody == nil && hasJSONArg(args) {
		var buf bytes.Buffer
		app := newJSONApp()
		app.Writer = &buf
		app.ErrWriter = os.Stderr
		err = app.RunContext(ctx, args)
		return buf.String(), err
	}

	select {
	case <-captureGate:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	defer func() { captureGate <- struct{}{} }()

	r, w, pipeErr := os.Pipe()
	if pipeErr != nil {
		return "", pipeErr
	}

	oldExit := cli.OsExiter
	cli.OsExiter = func(int) {}
	oldStdout := os.Stdout
	os.Stdout = w

	var buf bytes.Buffer
	readDone := make(chan struct{})
	go func() {
		_, _ = io.Copy(&buf, r)
		close(readDone)
	}()

	// Close the write end and restore stdout before reading buf. A deferred
	// restore still runs if RunContext panics, but the returned string is
	// filled only after the reader has drained the pipe.
	closed := false
	closePipe := func() {
		if closed {
			return
		}
		closed = true
		_ = w.Close()
		os.Stdout = oldStdout
		<-readDone
		_ = r.Close()
		cli.OsExiter = oldExit
	}
	defer closePipe()

	if captureBody != nil {
		err = captureBody(ctx)
	} else {
		app := NewApp()
		app.Writer = w
		app.ErrWriter = os.Stderr
		err = app.RunContext(ctx, args)
	}
	closePipe()
	stdout = buf.String()
	return stdout, err
}
