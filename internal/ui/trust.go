package ui

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/verdantran/meshcore-tui/internal/config"
	"github.com/verdantran/meshcore-tui/internal/radio"
)

// The radio is handed every repeater password the app logs in with, and anything can claim another radio's
// name or key, so saved passwords only go to a radio that has just proved, by signing, that it holds the key
// saved for this connection.

type radioTrust int

const (
	trustChecking radioTrust = iota
	trustVerified
	trustNew      // proved its own key, but hasn't been trusted yet for saved passwords
	trustUnproven // it can't sign, so it can't prove which radio it is
	trustChanged  // it isn't the radio saved for this connection
)

// checkDomain starts every challenge, so a signed one can never pass for a signed channel message.
const checkDomain = "meshcore-tui radio check v1 "

type radioCheckedMsg struct {
	gen  int
	key  [32]byte
	data []byte
	sig  [64]byte
	err  error
}

// checkRadio asks the radio to sign a fresh challenge with its own key.
func (m *Model) checkRadio() tea.Cmd {
	m.trustGen++
	gen := m.trustGen
	m.trust = trustChecking
	if m.ready.Console {
		m.trust, m.renewKey, m.renewFor = trustVerified, false, nil // a repeater on its own console logs in locally; no passwords go to it
		return nil
	}
	signer, ok := m.radio.(radio.Signer)
	if !ok || m.canSign() != nil {
		m.renewKey, m.renewFor = false, nil
		m.radioUnproven("it can't sign")
		return nil
	}
	nonce := make([]byte, 32)
	rand.Read(nonce)
	data := append([]byte(checkDomain), nonce...)
	key := m.ready.Self.PubKey
	return m.radioCall(func(ctx context.Context) tea.Msg {
		sig, err := signer.Sign(ctx, data)
		return radioCheckedMsg{gen: gen, key: key, data: data, sig: sig, err: err}
	})
}

func (m *Model) radioChecked(msg radioCheckedMsg) {
	if msg.gen != m.trustGen || msg.key != m.ready.Self.PubKey {
		return // an answer from an earlier connection or check
	}
	proved := msg.err == nil && ed25519.Verify(msg.key[:], msg.data, msg.sig[:])
	key := radio.KeyHex(msg.key[:])
	dev, saved := m.savedDevice()
	other, relayed := m.keySavedElsewhere(key)
	usbName, sameUSB := m.keyTrustedOnUSB(key)
	renew := m.renewKey || (m.renewFor != nil && *m.renewFor == msg.key)
	m.renewKey, m.renewFor = false, nil
	switch {
	case proved && relayed:
		m.radioChanged("its key belongs to " + other + ", saved at another Bluetooth address; something may be passing your radio's answers on")
	case proved && (m.target.Kind == "SIM" || renew):
		m.trust = trustVerified
		if saved && dev.Key != key {
			m.pinRadio(key)
		}
		m.addLog(m.now, "RADIO VERIFIED  confirmed radio identity (key "+key[:8]+")", radio.ToneOK)
	case proved && saved && dev.Key == key:
		m.trust = trustVerified
		m.addLog(m.now, "RADIO VERIFIED  "+dev.Name+" (key "+key[:8]+")", radio.ToneOK)
	case proved && sameUSB && (!saved || dev.Key == ""):
		m.trust = trustVerified
		if saved {
			m.pinRadio(key)
		}
		m.addLog(m.now, "RADIO VERIFIED  "+usbName+" (key "+key[:8]+")", radio.ToneOK)
	case proved && (!saved || dev.Key == ""):
		m.trust = trustNew
		m.addLog(m.now, "NEW RADIO  key "+key[:8]+" isn't trusted yet — run :radio trust before saved repeater passwords will be sent automatically", radio.ToneInfo)
	case proved:
		m.radioChanged(fmt.Sprintf("it proved key %s, but %s was saved with key %s", key[:8], dev.Name, dev.Key[:min(8, len(dev.Key))]))
	case msg.err != nil:
		// The check didn't get through, which says nothing about which radio this is: it's tried again on reconnecting.
		m.radioUnproven("the check didn't go through: " + radio.Explain(msg.err))
	case saved && dev.Key != "":
		m.radioChanged("its signature doesn't match the key it claims, " + dev.Name + "'s")
	default:
		m.radioUnproven("it can't sign")
	}
}

// wifiNote says once that a WiFi link is plain TCP, which carries every channel secret on each connect.
func (m *Model) wifiNote() {
	if m.wifiNoted || m.radio == nil || m.radio.Transport() != "TCP" {
		return
	}
	m.wifiNoted = true
	m.addLog(m.now, "WIFI WARNING  WiFi links aren't encrypted: anyone on this network could read or alter your messages, channel secrets, and passwords", radio.ToneWarn)
}

func (m *Model) radioUnproven(why string) {
	m.trust, m.trustWhy = trustUnproven, why
	m.addLog(m.now, "RADIO NOT VERIFIED  "+why+", so you'll be asked before sending saved passwords", radio.ToneWarn)
}

// keySavedElsewhere finds a Bluetooth device saved at another address that proved this key. A radio has one
// address, so the same key answering from a second one is something in between, passing its answers on.
func (m *Model) keySavedElsewhere(key string) (string, bool) {
	if m.opt.Config == nil || m.target.Kind != "BLE" {
		return "", false
	}
	for _, d := range m.opt.Config.Devices {
		if d.Kind == "BLE" && d.Key == key && d.Addr != m.target.Addr {
			return d.Name, true
		}
	}
	return "", false
}

// keyTrustedOnUSB finds an already-trusted USB radio with this key at another port name, so moving
// cables doesn't require re-trusting a radio that just proved it holds your trusted key.
func (m *Model) keyTrustedOnUSB(key string) (string, bool) {
	if m.opt.Config == nil || m.target.Kind != "USB" {
		return "", false
	}
	for _, d := range m.opt.Config.Devices {
		if d.Kind == "USB" && d.Key == key && d.Addr != m.target.Addr {
			return d.Name, true
		}
	}
	return "", false
}

// radioChanged is a radio that answered as a different one from the radio this connection was saved with.
func (m *Model) radioChanged(why string) {
	m.trust = trustChanged
	m.fail("DIFFERENT RADIO  " + why + ". Saved repeater passwords won't be sent automatically. If this is your radio with a new or restored key, run :radio trust")
	m.pushToast("⚠ Different radio detected", why+". If this is your radio with a new key, run :radio trust.")
}

// savedDevice is the saved device this connection was made to.
func (m *Model) savedDevice() (config.Device, bool) {
	if m.opt.Config == nil {
		return config.Device{}, false
	}
	for _, d := range m.opt.Config.Devices {
		if d.Kind == m.target.Kind && d.Addr == m.target.Addr {
			return d, true
		}
	}
	return config.Device{}, false
}

// expectNewKey is for when the radio's identity has just changed, by a reset, an import or a restore: its next proof
// is saved as the new one. The saved key is forgotten too, so that holds after the app is closed, as the radio may
// not prove itself again until it's next connected.
func (m *Model) expectNewKey() {
	m.renewKey = true
	if _, saved := m.savedDevice(); saved {
		m.pinRadio("")
	}
}

func (m *Model) pinRadio(key string) {
	for i, d := range m.opt.Config.Devices {
		if d.Kind == m.target.Kind && d.Addr == m.target.Addr {
			m.opt.Config.Devices[i].Key = key
			m.saveConfig()
		}
	}
}

// savedPasswordsOK reports whether saved passwords may go to the radio without asking, and why not.
func (m *Model) savedPasswordsOK() (bool, string) {
	switch {
	case m.trust == trustChanged:
		return false, "this isn't the radio they were saved with"
	case m.trust == trustNew:
		return false, "this radio hasn't been trusted yet (run :radio trust)"
	case m.trust != trustVerified:
		return false, "this radio hasn't proved which radio it is"
	case m.target.Kind == "TCP":
		return false, "the WiFi link to the radio isn't encrypted"
	}
	return true, ""
}

func (m *Model) trustText() string {
	switch m.trust {
	case trustVerified:
		return "verified · key " + radio.KeyHex(m.ready.Self.PubKey[:4])
	case trustNew:
		return "new radio (key " + radio.KeyHex(m.ready.Self.PubKey[:4]) + ") · run :radio trust to allow saved passwords"
	case trustUnproven:
		return "not verified: " + m.trustWhy
	case trustChanged:
		return "⚠ not the radio saved for this connection · :radio trust if it's yours"
	}
	return "checking…"
}

func (m *Model) identityRow() devRow {
	hint := "Saved repeater passwords are only sent automatically once your radio proves its identity."
	if safe, why := m.savedPasswordsOK(); !safe {
		hint += " Right now you'll be asked first: " + why + "."
	}
	return devRow{id: "identity", group: "Security", label: "This radio", value: m.trustText(), kind: rowAction, hint: hint,
		press: func(m *Model) tea.Cmd {
			k := m.ready.Self.PubKey
			full := radio.KeyHex(k[:])
			if m.trust == trustNew || m.trust == trustChanged {
				m.ask("Trust this radio (key "+full[:8]+") so saved repeater passwords can be sent automatically?", "trust", func() tea.Cmd {
					approved := k
					m.renewFor = &approved
					return m.checkRadio()
				})
				return nil
			}
			m.addLog(m.now, "RADIO  "+m.trustText()+" · key "+full, radio.ToneInfo)
			return nil
		}}
}

func radioCommand() command {
	return command{name: "radio", args: "console | backup | restore [file] | trust", help: "open your radio's console, back up or restore it, or trust a radio with a new key",
		run: func(m *Model, a []string) error {
			switch {
			case len(a) == 1 && a[0] == "backup":
				return m.startBackup()
			case len(a) == 1 && a[0] == "console":
				return m.openConsole()
			case len(a) >= 1 && a[0] == "restore":
				return m.startRestore(strings.Join(a[1:], " "))
			case len(a) != 1 || a[0] != "trust":
				return fmt.Errorf("radio takes console, backup, restore or trust")
			}
			switch m.trust {
			case trustNew, trustChanged:
				approved := m.ready.Self.PubKey
				m.renewFor = &approved
				m.queued = m.checkRadio()
				return nil
			case trustUnproven:
				return fmt.Errorf("this radio couldn't prove its identity, so it can't be trusted")
			default:
				return fmt.Errorf("this radio is already verified")
			}
		}}
}
