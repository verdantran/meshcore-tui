package repeaterserial

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"go.bug.st/serial"

	"github.com/verdantran/meshcore-tui/internal/radio"
)

// USB is whatever answers on a serial port: a companion radio if the handshake works, otherwise a
// repeater's own console. The companion goes first so the usual case isn't slowed by probing.
type USB struct {
	port         string
	newCompanion func() radio.Radio
	open         func() (io.ReadWriteCloser, error)
	events       chan radio.Event

	mu     sync.Mutex
	inner  radio.Radio
	cancel context.CancelFunc
	closed bool
}

func NewUSB(port string) *USB {
	return &USB{port: port, events: make(chan radio.Event, 256),
		newCompanion: func() radio.Radio { return radio.NewSerial(port) },
		open:         func() (io.ReadWriteCloser, error) { return openPort(port) }}
}

func openPort(port string) (io.ReadWriteCloser, error) {
	return serial.Open(port, &serial.Mode{BaudRate: 115200})
}

func (u *USB) cur() radio.Radio {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.inner
}

func (u *USB) set(r radio.Radio) {
	u.mu.Lock()
	u.inner = r
	u.mu.Unlock()
}

func (u *USB) Events() <-chan radio.Event { return u.events }
func (u *USB) Transport() string          { return "USB" }

func (u *USB) Describe() string {
	if r := u.cur(); r != nil {
		return r.Describe()
	}
	return u.port
}

func (u *USB) isClosed() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.closed
}

func (u *USB) Close() error {
	u.mu.Lock()
	cancel := u.cancel
	r := u.inner
	if cancel != nil || r != nil {
		u.closed = true
	}
	u.cancel, u.inner = nil, nil
	u.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if r != nil {
		return r.Close()
	}
	return nil
}

func (u *USB) Start(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	comp := u.newCompanion()
	u.mu.Lock()
	u.closed = false
	u.inner = comp
	u.cancel = cancel
	u.mu.Unlock()
	comp.Start(ctx)
	go u.watch(ctx, comp)
}

// watch passes the companion's events on. A failed step is held until the next event shows whether
// the connect gave up; if it did, the port is probed for a repeater console before reporting failure.
func (u *USB) watch(ctx context.Context, comp radio.Radio) {
	var held *radio.BootStep
	for {
		var e radio.Event
		select {
		case e = <-comp.Events():
		case <-ctx.Done():
			return
		}
		if step, ok := e.(radio.BootStep); ok && step.State == radio.StepFail {
			if held != nil && !u.send(ctx, *held) {
				return
			}
			held = &step
			continue
		}
		if f, ok := e.(radio.Fatal); ok {
			comp.Close()
			if u.isClosed() || ctx.Err() != nil {
				return
			}
			if rep := u.probe(ctx); rep != nil {
				u.mu.Lock()
				if u.closed {
					u.mu.Unlock()
					rep.Close()
					return
				}
				u.inner = rep
				u.mu.Unlock()
				if !u.send(ctx, radio.BootStep{Key: "hello", Label: "HELLO", Detail: "no companion here; found a repeater console", State: radio.StepOK}) {
					rep.Close()
					return
				}
				rep.Start(ctx)
				u.forward(ctx, rep)
				return
			}
			if held != nil && !u.send(ctx, *held) {
				return
			}
			if !u.send(ctx, f) {
				return
			}
			continue
		}
		if held != nil {
			if !u.send(ctx, *held) {
				return
			}
			held = nil
		}
		if !u.send(ctx, e) {
			return
		}
	}
}

// send passes an event on unless ctx ends first, so a closed link leaves no goroutine behind.
func (u *USB) send(ctx context.Context, e radio.Event) bool {
	select {
	case u.events <- e:
		return true
	case <-ctx.Done():
		return false
	}
}

func (u *USB) probe(ctx context.Context) *Repeater {
	rw, err := u.open()
	if err != nil {
		return nil
	}
	con := NewConsole(rw)
	pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if _, ok := Probe(pctx, con); !ok {
		con.Close()
		return nil
	}
	return NewRepeater(u.port, con, u.open)
}

func (u *USB) forward(ctx context.Context, r radio.Radio) {
	for {
		select {
		case e := <-r.Events():
			if !u.send(ctx, e) {
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

var (
	_ radio.Radio = (*USB)(nil)
	_ radio.Radio = (*Repeater)(nil)
)

func (u *USB) ready() (radio.Radio, error) {
	if r := u.cur(); r != nil {
		return r, nil
	}
	return nil, ErrClosed
}

func (u *USB) SendText(ctx context.Context, to [32]byte, text string) (radio.Sent, error) {
	r, err := u.ready()
	if err != nil {
		return radio.Sent{}, err
	}
	return r.SendText(ctx, to, text)
}
func (u *USB) SendChannel(ctx context.Context, idx int, text string) error {
	r, err := u.ready()
	if err != nil {
		return err
	}
	return r.SendChannel(ctx, idx, text)
}
func (u *USB) ResetPath(ctx context.Context, k [32]byte) error {
	r, err := u.ready()
	if err != nil {
		return err
	}
	return r.ResetPath(ctx, k)
}
func (u *USB) SyncContacts(ctx context.Context) ([]radio.Contact, error) {
	r, err := u.ready()
	if err != nil {
		return nil, err
	}
	return r.SyncContacts(ctx)
}
func (u *USB) SaveContact(ctx context.Context, c radio.Contact) error {
	r, err := u.ready()
	if err != nil {
		return err
	}
	return r.SaveContact(ctx, c)
}
func (u *USB) RemoveContact(ctx context.Context, k [32]byte) error {
	r, err := u.ready()
	if err != nil {
		return err
	}
	return r.RemoveContact(ctx, k)
}
func (u *USB) Trace(ctx context.Context, path []byte, size int) (uint32, error) {
	r, err := u.ready()
	if err != nil {
		return 0, err
	}
	return r.Trace(ctx, path, size)
}
func (u *USB) DiscoverPath(ctx context.Context, k [32]byte) error {
	r, err := u.ready()
	if err != nil {
		return err
	}
	return r.DiscoverPath(ctx, k)
}
func (u *USB) AdvertPath(ctx context.Context, k [32]byte) (radio.AdvertPath, error) {
	r, err := u.ready()
	if err != nil {
		return radio.AdvertPath{}, err
	}
	return r.AdvertPath(ctx, k)
}
func (u *USB) ExportContact(ctx context.Context, k [32]byte) (string, error) {
	r, err := u.ready()
	if err != nil {
		return "", err
	}
	return r.ExportContact(ctx, k)
}
func (u *USB) ImportContact(ctx context.Context, link string) error {
	r, err := u.ready()
	if err != nil {
		return err
	}
	return r.ImportContact(ctx, link)
}
func (u *USB) AutoAdd(ctx context.Context) (radio.AutoAdd, error) {
	r, err := u.ready()
	if err != nil {
		return radio.AutoAdd{}, err
	}
	return r.AutoAdd(ctx)
}
func (u *USB) SetAutoAdd(ctx context.Context, a radio.AutoAdd) error {
	r, err := u.ready()
	if err != nil {
		return err
	}
	return r.SetAutoAdd(ctx, a)
}
func (u *USB) Login(ctx context.Context, k [32]byte, password string) error {
	r, err := u.ready()
	if err != nil {
		return err
	}
	return r.Login(ctx, k, password)
}
func (u *USB) Logout(ctx context.Context, k [32]byte) error {
	r, err := u.ready()
	if err != nil {
		return err
	}
	return r.Logout(ctx, k)
}
func (u *USB) RequestStatus(ctx context.Context, k [32]byte) error {
	r, err := u.ready()
	if err != nil {
		return err
	}
	return r.RequestStatus(ctx, k)
}
func (u *USB) RequestTelemetry(ctx context.Context, k [32]byte) error {
	r, err := u.ready()
	if err != nil {
		return err
	}
	return r.RequestTelemetry(ctx, k)
}
func (u *USB) BinaryRequest(ctx context.Context, k [32]byte, data []byte) (uint32, error) {
	r, err := u.ready()
	if err != nil {
		return 0, err
	}
	return r.BinaryRequest(ctx, k, data)
}
func (u *USB) SendCLI(ctx context.Context, k [32]byte, command string) error {
	r, err := u.ready()
	if err != nil {
		return err
	}
	return r.SendCLI(ctx, k, command)
}

func (u *USB) Device() radio.Device {
	if r := u.cur(); r != nil {
		return r.Device()
	}
	return nil
}

var errNoSigning = errors.New("this radio can't sign messages")

func (u *USB) signer() (radio.Signer, error) {
	r := u.cur()
	if r == nil {
		return nil, ErrClosed
	}
	if s, ok := r.(radio.Signer); ok {
		return s, nil
	}
	return nil, errNoSigning
}

func (u *USB) SendChannelAt(ctx context.Context, idx int, text string) (uint32, error) {
	s, err := u.signer()
	if err != nil {
		return 0, err
	}
	return s.SendChannelAt(ctx, idx, text)
}

func (u *USB) Sign(ctx context.Context, data []byte) ([64]byte, error) {
	s, err := u.signer()
	if err != nil {
		return [64]byte{}, err
	}
	return s.Sign(ctx, data)
}

func (u *USB) SendChannelData(ctx context.Context, idx int, dataType uint16, data []byte) error {
	s, err := u.signer()
	if err != nil {
		return err
	}
	return s.SendChannelData(ctx, idx, dataType, data)
}

func (u *USB) Channels(ctx context.Context) ([]radio.Channel, error) {
	r, err := u.ready()
	if err != nil {
		return nil, err
	}
	return r.Channels(ctx)
}
func (u *USB) SetChannel(ctx context.Context, c radio.Channel) error {
	r, err := u.ready()
	if err != nil {
		return err
	}
	return r.SetChannel(ctx, c)
}
