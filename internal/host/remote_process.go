package host

import (
	"context"
	"fmt"
	"io"
	"sync"
)

// Start implements Host.
func (r *Remote) Start(cmd Command) (Process, error) {
	r.mu.Lock()
	conn := r.conn
	r.nextID++
	id := r.nextID
	r.mu.Unlock()
	if conn == nil {
		return nil, ErrDisconnected
	}

	p := &remoteProcess{conn: conn, id: id, out: newBufPipe(), exit: make(chan error, 1)}
	conn.mu.Lock()
	conn.procs[id] = p
	conn.mu.Unlock()

	if _, err := r.callOn(context.Background(), conn, request{Op: opStart, Cmd: cmd, Proc: id}); err != nil {
		conn.mu.Lock()
		delete(conn.procs, id)
		conn.mu.Unlock()

		return nil, fmt.Errorf("start %s: %w", cmd.Name, err)
	}

	return p, nil
}

// Dial connects to a TCP address as seen from the agent, such as a web
// page a language server serves on the loopback address there.
func (r *Remote) Dial(addr string) (io.ReadWriteCloser, error) {
	r.mu.Lock()
	conn := r.conn
	r.nextID++
	id := r.nextID
	r.mu.Unlock()
	if conn == nil {
		return nil, ErrDisconnected
	}

	p := &remoteProcess{conn: conn, id: id, out: newBufPipe(), exit: make(chan error, 1)}
	conn.mu.Lock()
	conn.procs[id] = p
	conn.mu.Unlock()

	if _, err := r.callOn(context.Background(), conn, request{Op: opDial, Path: addr, Proc: id}); err != nil {
		conn.mu.Lock()
		delete(conn.procs, id)
		conn.mu.Unlock()

		return nil, fmt.Errorf("dial %s on %s: %w", addr, r.name, err)
	}

	return remoteConnStream{p}, nil
}

// remoteConnStream is a connection made by the agent.
type remoteConnStream struct {
	p *remoteProcess
}

func (c remoteConnStream) Read(b []byte) (int, error) { return c.p.out.Read(b) }

func (c remoteConnStream) Write(b []byte) (int, error) { return processInput(c).Write(b) }

func (c remoteConnStream) Close() error { return c.p.Kill() }

// remoteProcess is a process running on the agent side.
type remoteProcess struct {
	conn     *remoteConn
	id       uint64
	out      *bufPipe
	exit     chan error
	exitOnce sync.Once
}

func (p *remoteProcess) deliver(resp response) {
	if resp.Done {
		p.out.CloseWithError(nil)
		p.exitOnce.Do(func() { p.exit <- fromWire(resp.Err) })

		return
	}

	p.out.Write(resp.Data)
}

func (p *remoteProcess) fail(err error) {
	p.out.CloseWithError(err)
	p.exitOnce.Do(func() { p.exit <- err })
}

func (p *remoteProcess) Stdin() io.WriteCloser { return processInput{p} }

func (p *remoteProcess) Stdout() io.Reader { return p.out }

func (p *remoteProcess) Wait() error {
	err := <-p.exit
	p.exit <- err

	return err
}

func (p *remoteProcess) Kill() error {
	return p.conn.send(request{Op: opKill, Proc: p.id})
}

// processInput forwards writes to the stdin of a remote process.
type processInput struct {
	p *remoteProcess
}

func (in processInput) Write(data []byte) (int, error) {
	// gob sends an empty slice as nil, there is nothing to send anyway.
	if len(data) == 0 {
		return 0, nil
	}

	if err := in.p.conn.send(request{Op: opStdin, Proc: in.p.id, Data: data}); err != nil {
		return 0, ErrDisconnected
	}

	return len(data), nil
}

func (in processInput) Close() error {
	return in.p.conn.send(request{Op: opStdinClose, Proc: in.p.id})
}
