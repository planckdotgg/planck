package session

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"slices"
	"time"

	"github.com/planckdotgg/planck/pkg/transport"
	"github.com/planckdotgg/planck/pkg/wire"
	"github.com/quic-go/quic-go"
)

const filesDisabled = "File transfers are disabled on this host"
const filesUnavailable = "This host does not support file transfers"
const fileTimeout = 30 * time.Second

// h.mu ties the offer and the final publication to the same live, paired session.
type incomingFiles struct {
	offer    *wire.FileOffer
	next     uint32
	received uint64
	active   bool
	ctx      context.Context
	cancel   context.CancelFunc
	idle     *time.Timer
}

// SetFileTransfer revokes active transfers immediately. A client that didn't
// negotiate file streams needs to reconnect after enabling them.
func (h *Host) SetFileTransfer(allow bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.filesAllowed.Store(allow)
	if !allow {
		h.cancelFilesLocked()
	}
}

func (h *Host) cancelFilesLocked() {
	if in := h.incoming; in != nil {
		in.idle.Stop()
		in.cancel()
		h.incoming = nil
	}
}

func (h *Host) fileControl(s *transport.Session, msg wire.Message) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cur == nil || h.cur.sess != s {
		return
	}
	switch m := msg.(type) {
	case *wire.FileCancel:
		if h.incoming != nil && h.incoming.offer.TransferID == m.TransferID {
			h.cancelFilesLocked()
		}
	case *wire.FileOffer:
		decision := &wire.FileDecision{TransferID: m.TransferID}
		switch {
		case !h.filesAllowed.Load():
			decision.Reason = filesDisabled
		case h.incoming != nil:
			decision.Reason = "A transfer is already in progress"
		case !validOffer(m):
			decision.Reason = errInvalidFile.Error()
		default:
			ctx, cancel := context.WithCancel(context.Background())
			in := &incomingFiles{offer: m, ctx: ctx, cancel: cancel}
			h.incoming = in
			h.waitFileLocked(in)
			decision.Accepted = true
			decision.Destination = fileDestination
		}
		if err := s.SendControl(decision); err != nil && decision.Accepted {
			h.cancelFilesLocked()
		}
	}
}

func (h *Host) waitFileLocked(in *incomingFiles) {
	next := in.next
	in.idle = time.AfterFunc(fileTimeout, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.incoming == in && !in.active && in.next == next {
			h.cancelFilesLocked()
		}
	})
}

func (h *Host) receiveFile(s *transport.Session, hdr wire.FileHeader, str *quic.ReceiveStream) {
	h.mu.Lock()
	in := h.incoming
	if h.cur == nil || h.cur.sess != s || in == nil || in.active || hdr.TransferID != in.offer.TransferID || hdr.FileIndex != in.next || hdr.DeclaredSize != in.offer.Files[in.next].Size {
		h.mu.Unlock()
		return
	}
	in.active = true
	in.idle.Stop()
	h.mu.Unlock()
	stop := context.AfterFunc(in.ctx, func() { str.CancelRead(1) })
	defer stop()
	last := time.Now()
	_ = str.SetReadDeadline(last.Add(fileTimeout))
	progress := func(n uint64) {
		if time.Since(last) >= 100*time.Millisecond {
			last = time.Now()
			_ = str.SetReadDeadline(last.Add(fileTimeout))
			_ = s.SendControl(&wire.FileProgress{TransferID: hdr.TransferID, BytesReceived: in.received + n, FilesCompleted: in.next})
		}
	}
	publish := func(link func() error) error {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.incoming != in {
			return context.Canceled
		}
		select {
		case <-s.Done():
			return transport.ErrClosed
		default:
			return link()
		}
	}
	err := withDestination(h.cfg.FileTransferDir, func(dir string) error {
		return saveFile(in.ctx, dir, hdr, in.offer.Files[in.next].Path, str, progress, publish)
	})
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.incoming != in {
		return
	}
	p := &wire.FileProgress{TransferID: hdr.TransferID}
	if err != nil {
		p.Error = "Host could not verify or save the file"
		p.Done = true
	} else {
		in.received += hdr.DeclaredSize
		in.next++
		p.Done = int(in.next) == len(in.offer.Files)
	}
	p.BytesReceived, p.FilesCompleted = in.received, in.next
	if err := s.SendControl(p); err != nil || p.Done {
		h.cancelFilesLocked()
	} else {
		in.active = false
		h.waitFileLocked(in)
	}
}

type FileStatus struct {
	ID, Total, Received uint64
	Count, Completed    int
	Done                bool
	Error               string
}
type outgoingFiles struct {
	s       *transport.Session
	id      uint64
	cancel  context.CancelFunc
	replies chan wire.Message
}

func fileRefusal(s *transport.Session) string {
	if s != nil && s.PeerFeatures()&wire.FeatureFilesDisabled != 0 {
		return filesDisabled
	}
	if s == nil || s.PeerFeatures()&wire.FeatureFileTransfer == 0 {
		return filesUnavailable
	}
	return ""
}
func (c *Client) FileRefusal() string { return fileRefusal(c.liveSession()) }

func (c *Client) fileControl(s *transport.Session, msg wire.Message) {
	var id uint64
	switch m := msg.(type) {
	case *wire.FileDecision:
		id = m.TransferID
	case *wire.FileProgress:
		id = m.TransferID
	case *wire.FileCancel:
		id = m.TransferID
	default:
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.outgoing
	if out != nil && out.s == s && id == out.id {
		select {
		case out.replies <- msg:
		default:
			out.cancel()
		}
	}
}

func (c *Client) CancelFileTransfer(id uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if out := c.outgoing; out != nil && out.id == id {
		out.cancel()
	}
}

// SendFiles starts a batch. Updates run serially off the UI thread.
func (c *Client) SendFiles(paths []string, update func(FileStatus)) (uint64, error) {
	s := c.liveSession()
	if reason := fileRefusal(s); reason != "" {
		return 0, errors.New(reason)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.outgoing != nil {
		return 0, errors.New("A transfer is already in progress")
	}
	var b [8]byte
	rand.Read(b[:])
	ctx, cancel := context.WithCancel(context.Background())
	out := &outgoingFiles{s: s, id: binary.BigEndian.Uint64(b[:]) | 1, cancel: cancel, replies: make(chan wire.Message, 16)}
	c.outgoing = out
	paths = slices.Clone(paths)
	go func() {
		select {
		case <-s.Done():
			cancel()
		case <-ctx.Done():
		}
	}()
	go func() {
		defer cancel()
		status := FileStatus{ID: out.id}
		if update == nil {
			update = func(FileStatus) {}
		}
		err := out.send(ctx, paths, &status, update)
		if err != nil {
			_ = s.SendControl(&wire.FileCancel{TransferID: out.id})
			status.Error = err.Error()
			if ctx.Err() != nil {
				status.Error = "Transfer canceled"
			}
		}
		c.mu.Lock()
		c.outgoing = nil
		c.mu.Unlock()
		status.Done = true
		update(status)
	}()
	return out.id, nil
}

func (out *outgoingFiles) send(ctx context.Context, paths []string, status *FileStatus, update func(FileStatus)) error {
	m, sources, err := collectFiles(ctx, out.id, paths)
	if err != nil {
		return errInvalidFile
	}
	status.Count, status.Total = len(sources), m.TotalBytes
	update(*status)
	failed := errors.New("File transfer failed")
	if ctx.Err() != nil || out.s.SendControl(m) != nil {
		return failed
	}
	timer := time.NewTimer(fileTimeout)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return failed
	case reply := <-out.replies:
		d, ok := reply.(*wire.FileDecision)
		if !ok || !d.Accepted {
			if ok && d.Reason == filesDisabled {
				return errors.New(filesDisabled)
			}
			return errors.New("Host declined the transfer")
		}
	}
	for i, source := range sources {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		f, err := source.open()
		if err != nil {
			return errInvalidFile
		}
		sent := make(chan error, 1)
		go func() {
			defer f.Close()
			sent <- out.s.SendFileStream(ctx, wire.FileHeader{TransferID: out.id, FileIndex: uint32(i), DeclaredSize: m.Files[i].Size}, f)
		}()
		expected := status.Received + m.Files[i].Size
		timer.Reset(fileTimeout)
		for sent != nil || status.Completed == i {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-timer.C:
				return failed
			case err := <-sent:
				if err != nil {
					return failed
				}
				sent = nil
			case reply := <-out.replies:
				p, ok := reply.(*wire.FileProgress)
				if !ok || p.Error != "" || p.BytesReceived < status.Received || p.BytesReceived > expected {
					return failed
				}
				completed := int(p.FilesCompleted)
				if completed < status.Completed || completed > i+1 || completed == i+1 && p.BytesReceived != expected || p.Done != (completed == len(sources)) {
					return failed
				}
				timer.Reset(fileTimeout)
				status.Received, status.Completed = p.BytesReceived, int(p.FilesCompleted)
				update(*status)
			}
		}
	}
	return nil
}
