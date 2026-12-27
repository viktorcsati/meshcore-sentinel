package transport

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os/exec"
	"sync"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

// SubprocessTransport runs meshcore_bridge.py and exchanges NDJSON over stdio pipes.
type SubprocessTransport struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	events chan protocol.InboundEvent
	onLog  func(string)

	mu        sync.Mutex
	connected bool
	closed    bool
	done      chan struct{}
}

// NewSubprocessTransport starts command with args and begins reading NDJSON stdout.
func NewSubprocessTransport(command string, args []string, onLog func(string)) (*SubprocessTransport, error) {
	cmd := exec.Command(command, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	t := &SubprocessTransport{
		cmd:       cmd,
		stdin:     stdin,
		events:    make(chan protocol.InboundEvent, 128),
		onLog:     onLog,
		connected: true,
		done:      make(chan struct{}),
	}
	go t.readStderr(stderr)
	go t.readStdout(stdout)
	return t, nil
}

func (t *SubprocessTransport) readStdout(r io.Reader) {
	defer close(t.events)
	defer close(t.done)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		ev, err := protocol.DecodeInbound(line)
		if err != nil {
			t.log("bridge json decode error: " + err.Error())
			continue
		}
		t.events <- ev
	}
	t.mu.Lock()
	t.connected = false
	t.mu.Unlock()
	_ = t.cmd.Wait()
}

func (t *SubprocessTransport) readStderr(r io.Reader) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		t.log(sc.Text())
	}
}

func (t *SubprocessTransport) log(line string) {
	if t.onLog != nil {
		t.onLog(line)
	}
}

func (t *SubprocessTransport) Events() <-chan protocol.InboundEvent { return t.events }

func (t *SubprocessTransport) Send(_ context.Context, cmd protocol.OutboundCommand) error {
	payload, err := protocol.EncodeCommand(cmd)
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || !t.connected {
		return errors.New("subprocess transport not connected")
	}
	_, err = t.stdin.Write(payload)
	return err
}

func (t *SubprocessTransport) Connected() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.connected && !t.closed
}

func (t *SubprocessTransport) Close() error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.closed = true
	t.connected = false
	_ = t.stdin.Close()
	t.mu.Unlock()
	if t.cmd.Process != nil {
		_ = t.cmd.Process.Kill()
	}
	<-t.done
	return nil
}
