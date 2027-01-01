package channel

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/Sanickson/vpn2port/internal/access"
	"github.com/Sanickson/vpn2port/internal/app"
)

var errClosed = errors.New("нет связи с фоновой частью программы")

// Client это сторона окна: те же действия, что у app.Manager, но выполняет их фон.
type Client struct {
	// Trace пишет в app.log.
	trace func(string, ...any)

	mu       sync.Mutex
	out      *json.Encoder
	profiles []app.Profile
	states   map[string]app.State
	programs []access.Program
	requests []access.Request
	imports  []access.Import
	waiting  map[int]chan message
	last     int
	closed   bool

	onChange, onShow, onClose func()
}

// NewClient читает первое состояние от фона; дальше нужен Listen.
func NewClient(r io.Reader, w io.Writer, trace func(string, ...any)) (*Client, func(onChange, onShow, onClose func()), error) {
	c := &Client{trace: trace, out: json.NewEncoder(w), waiting: map[int]chan message{}}
	in := json.NewDecoder(bufio.NewReader(r))
	first := make(chan error, 1)
	go func() {
		var m message
		err := in.Decode(&m)
		if err == nil && (m.Kind != kindState || m.Version != Version) {
			err = fmt.Errorf("фон другой версии")
		}
		if err == nil {
			c.apply(m)
		}
		first <- err
	}()
	select {
	case err := <-first:
		if err != nil {
			return nil, nil, err
		}
	case <-time.After(10 * time.Second):
		return nil, nil, errClosed
	}
	listen := func(onChange, onShow, onClose func()) {
		c.mu.Lock()
		c.onChange, c.onShow, c.onClose = onChange, onShow, onClose
		c.mu.Unlock()
		go c.read(in)
	}
	return c, listen, nil
}

func (c *Client) apply(m message) {
	c.mu.Lock()
	c.profiles, c.states = m.Profiles, m.States
	c.programs, c.requests, c.imports = m.Programs, m.Requests, m.Imports
	c.mu.Unlock()
}

func (c *Client) read(in *json.Decoder) {
	for {
		var m message
		if in.Decode(&m) != nil {
			break
		}
		switch m.Kind {
		case kindState:
			c.apply(m)
			c.onChange()
		case kindShow:
			c.onShow()
		case kindReply:
			c.mu.Lock()
			ch := c.waiting[m.ID]
			delete(c.waiting, m.ID)
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
		}
	}
	c.mu.Lock()
	c.closed = true
	for id, ch := range c.waiting {
		close(ch)
		delete(c.waiting, id)
	}
	c.mu.Unlock()
	c.onClose()
}

func (c *Client) call(q request) (message, error) {
	ch := make(chan message, 1)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return message{}, errClosed
	}
	c.last++
	q.ID = c.last
	c.waiting[q.ID] = ch
	err := c.out.Encode(q)
	c.mu.Unlock()
	if err != nil {
		return message{}, errClosed
	}
	m, ok := <-ch
	if !ok {
		return m, errClosed
	}
	if m.Error != "" {
		return m, errors.New(m.Error)
	}
	return m, nil
}

// Ready сообщает фону, что окно показано.
func (c *Client) Ready() {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.out.Encode(request{Op: opReady})
}

func (c *Client) Profiles() []app.Profile {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.profiles)
}

func (c *Client) State(id string) app.State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.states[id]
}

func (c *Client) Log(id string) string {
	m, _ := c.call(request{Op: opLog, VPN: id})
	return m.Text
}

func (c *Client) FreeSocksPort() int {
	m, _ := c.call(request{Op: opFreePort})
	return m.Port
}

func (c *Client) HasSecrets(id string) bool {
	m, _ := c.call(request{Op: opHasSecrets, VPN: id})
	return m.Yes
}

func (c *Client) Save(p app.Profile, password, psk string) (string, error) {
	m, err := c.call(request{Op: opSave, Profile: &p, Password: password, PSK: psk})
	return m.Text, err
}

func (c *Client) Delete(id string) error {
	_, err := c.call(request{Op: opDelete, VPN: id})
	return err
}

func (c *Client) Connect(id string)    { _, _ = c.call(request{Op: opConnect, VPN: id}) }
func (c *Client) Disconnect(id string) { _, _ = c.call(request{Op: opDisconnect, VPN: id}) }

func (c *Client) Programs() []access.Program {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.programs)
}

func (c *Client) Requests() []access.Request {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.requests)
}

func (c *Client) Decide(id string, allow bool, vpns []string) error {
	_, err := c.call(request{Op: opDecide, Target: id, Allow: allow, VPNs: vpns})
	return err
}

func (c *Client) Imports() []access.Import {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.imports)
}

func (c *Client) DecideImport(id string, refs []string) error {
	_, err := c.call(request{Op: opImport, Target: id, VPNs: refs})
	return err
}

func (c *Client) SetAllowed(program string, vpns []string) error {
	_, err := c.call(request{Op: opAllow, Target: program, VPNs: vpns})
	return err
}

func (c *Client) Revoke(program string) error {
	_, err := c.call(request{Op: opRevoke, Target: program})
	return err
}

func (c *Client) Unpin(id string) { _, _ = c.call(request{Op: opUnpin, VPN: id}) }

func (c *Client) Trace(format string, args ...any) { c.trace(format, args...) }
