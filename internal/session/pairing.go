package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// PairedClientsFile holds the client certificates a host trusts, beside
// host.json.
const PairedClientsFile = "paired-clients.json"

// PairedClient is one client certificate the host trusts.
type PairedClient struct {
	Name     string    `json:"name"`
	Method   string    `json:"method"`
	PairedAt time.Time `json:"pairedAt"`
	// LastSeen is when the client last connected; zero before the first
	// connect after pairing was recorded.
	LastSeen time.Time `json:"lastSeen,omitzero"`
}

// TrustedViaTailnet reports whether the client paired by its Tailscale
// identity rather than a PIN.
func (c PairedClient) TrustedViaTailnet() bool { return strings.HasPrefix(c.Method, "tailscale:") }

// pairings is the host's set of trusted client fingerprints (lowercase hex
// SHA-256), saved as JSON. An empty path keeps it in memory.
type pairings struct {
	mu      sync.Mutex
	path    string
	clients map[string]PairedClient
	revoked map[string]bool
	// A failed write must not let the next reload resurrect a peer.
	pending map[string]bool
}

type pairingFile struct {
	Clients map[string]PairedClient `json:"clients"`
	Revoked map[string]bool         `json:"revoked,omitempty"`
}

func loadPairings(path string) (*pairings, error) {
	p := &pairings{path: path, clients: map[string]PairedClient{}, revoked: map[string]bool{}, pending: map[string]bool{}}
	if err := p.reloadLocked(); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *pairings) reloadLocked() error {
	if p.path == "" {
		return nil
	}
	var disk pairingFile
	b, err := os.ReadFile(p.path)
	if err == nil {
		if err := json.Unmarshal(b, &disk); err != nil {
			return fmt.Errorf("session: %s: %w", p.path, err)
		}
		if disk.Clients == nil && disk.Revoked == nil {
			// The original file was a bare fingerprint map.
			if err := json.Unmarshal(b, &disk.Clients); err != nil {
				return fmt.Errorf("session: %s: %w", p.path, err)
			}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if disk.Clients == nil {
		disk.Clients = map[string]PairedClient{}
	}
	if disk.Revoked == nil {
		disk.Revoked = map[string]bool{}
	}
	maps.Copy(disk.Revoked, p.pending)
	for key := range disk.Revoked {
		delete(disk.Clients, key)
	}
	p.clients, p.revoked = disk.Clients, disk.Revoked
	return nil
}

func (p *pairings) lookup(fp [32]byte) (PairedClient, bool) {
	c, ok, _ := p.reloadPeer(fp)
	return c, ok
}

func (p *pairings) reloadPeer(fp [32]byte) (PairedClient, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.reloadLocked(); err != nil {
		return PairedClient{}, false, err
	}
	c, ok := p.clients[hex.EncodeToString(fp[:])]
	return c, ok, nil
}

// Lock a stable sibling, not the inode replaced by writeAtomic. Closing
// the handle releases the lock even when the process exits mid-update.
func (p *pairings) beginLocked() (func(), error) {
	if p.path == "" {
		return func() {}, nil
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(p.path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(time.Second)
	for {
		ok, err := tryPairingLock(f)
		if err != nil {
			f.Close()
			return nil, err
		}
		if ok {
			break
		}
		if time.Now().After(deadline) {
			f.Close()
			return nil, errors.New("session: pairing file busy")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := p.reloadLocked(); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

func (p *pairings) add(fp [32]byte, c PairedClient) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	unlock, err := p.beginLocked()
	if err != nil {
		return err
	}
	defer unlock()
	key := hex.EncodeToString(fp[:])
	if _, blocked := p.revoked[key]; blocked && c.Method != "pin" {
		return errors.New("device revoked: enter the host's PIN")
	}
	clients, revoked := maps.Clone(p.clients), maps.Clone(p.revoked)
	clients[key] = c
	delete(revoked, key)
	return p.saveLocked(clients, revoked)
}

// seen checks trust and records a connection in one transaction.
func (p *pairings) seen(fp [32]byte, t time.Time) (PairedClient, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	unlock, err := p.beginLocked()
	if err != nil {
		return PairedClient{}, false, err
	}
	defer unlock()
	key := hex.EncodeToString(fp[:])
	c, ok := p.clients[key]
	if !ok {
		return PairedClient{}, false, nil
	}
	c.LastSeen = t
	clients := maps.Clone(p.clients)
	clients[key] = c
	return c, true, p.saveLocked(clients, p.revoked)
}

// remove forgets the clients whose fingerprints (lowercase hex) are in
// fps, or every client when fps is nil, even if persistence fails.
func (p *pairings) remove(fps []string) ([]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	unlock, err := p.beginLocked()
	if err == nil {
		defer unlock()
	}
	var gone []string
	for key := range p.clients {
		if fps == nil || slices.Contains(fps, key) {
			gone = append(gone, key)
			delete(p.clients, key)
			p.revoked[key] = true
			p.pending[key] = true
		}
	}
	if err != nil {
		return gone, err
	}
	if len(p.pending) == 0 {
		return gone, nil
	}
	return gone, p.saveLocked(p.clients, p.revoked)
}

func (p *pairings) saveLocked(clients map[string]PairedClient, revoked map[string]bool) error {
	if p.path != "" {
		b, err := json.MarshalIndent(pairingFile{Clients: clients, Revoked: revoked}, "", "  ")
		if err != nil {
			return err
		}
		if err := writeAtomic(p.path, append(b, '\n')); err != nil {
			return err
		}
	}
	p.clients, p.revoked = clients, revoked
	clear(p.pending)
	return nil
}

func (p *pairings) list() map[string]PairedClient {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.reloadLocked() != nil {
		return nil
	}
	return maps.Clone(p.clients)
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// newPIN returns a uniformly random 6-digit PIN.
func newPIN() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}
