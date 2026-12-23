package transport

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/planckdotgg/planck/pkg/fec"
	"github.com/planckdotgg/planck/pkg/ratectl"
	"github.com/planckdotgg/planck/pkg/wire"
	"github.com/quic-go/quic-go"
)

var (
	ErrWrongRole      = errors.New("transport: not allowed in this session role")
	ErrNoPeer         = errors.New("transport: media peer address not known yet")
	ErrClosed         = errors.New("transport: session closed")
	ErrTooBig         = errors.New("transport: payload does not fit one media datagram")
	ErrControlBacklog = errors.New("transport: control send queue full")
	// ErrPeerUnsupported: the peer's Hello did not offer the feature.
	ErrPeerUnsupported = errors.New("transport: peer does not support this")
)

const (
	defaultPingInterval = 250 * time.Millisecond
	probeInterval       = 20 * time.Millisecond
	minPLIInterval      = 100 * time.Millisecond
	sentRingSize        = 256
	// redundantInputFor is how long after the client last saw a media
	// datagram go missing it sends each input event twice.
	redundantInputFor = 2 * time.Second
	// redundantInputAge bounds how old an event may be to go out again.
	redundantInputAge = 100 * time.Millisecond
)

// VideoSlice is one rebuilt slice. Data is valid only during the callback.
type VideoSlice struct {
	Info      wire.VideoInfo
	Index     int
	Data      []byte
	Recovered bool
}

// Handlers receive media and control messages. Media handlers run on the
// session's receive goroutine and Control on its control goroutine; byte
// slices are valid only during the call. Handlers must not call Close
// synchronously. Nil handlers are skipped.
type Handlers struct {
	VideoSlice func(VideoSlice)
	VideoFrame func(info wire.VideoInfo, frame []byte)
	Audio      func(h wire.AudioHeader, opus []byte)
	// Mic receives the client's microphone (host only). Setting it offers
	// wire.FeatureMic.
	Mic func(h wire.AudioHeader, payload []byte)
	// Input receives the client's input (host only), with the session it
	// came on.
	Input      func(s *Session, in wire.Input)
	InputState func(*Session, *wire.InputState)
	InputSync  bool
	Rumble     func(r wire.Rumble)
	Control    func(m wire.Message)
	// Clipboard receives the peer's clipboard items on their own goroutine;
	// the item is the handler's to keep. Setting it offers
	// wire.FeatureClipboard.
	Clipboard     func(c *wire.Clip)
	FilesDisabled bool
	FileControl   func(*Session, wire.Message)
	FileStream    func(*Session, wire.FileHeader, *quic.ReceiveStream)
}

// features are the Hello bits a side with these handlers offers.
func (h Handlers) features() uint32 {
	f := wire.FeaturePeerState
	if h.FilesDisabled {
		f |= wire.FeatureFilesDisabled
	} else if h.FileControl != nil {
		f |= wire.FeatureFileTransfer
	}
	if h.InputState != nil || h.InputSync {
		f |= wire.FeatureInputSync
	}
	if h.Clipboard != nil {
		f |= wire.FeatureClipboard
	}
	return f
}

// SessionStats are cumulative counters.
type SessionStats struct {
	PacketsSent      uint64
	PacketsReceived  uint64
	AuthFailures     uint64
	SimulatedDrops   uint64
	FramesComplete   uint64
	FramesLost       uint64
	SlicesRecovered  uint64
	PLIsSent         uint64
	PLIsReceived     uint64
	FeedbackReceived uint64
	// InputResent counts the client's redundant input copies, and
	// InputDuplicates the copies the host dropped.
	InputResent     uint64
	InputDuplicates uint64
	// FramesPartial counts intra frames handed on with chunks missing.
	FramesPartial uint64
	// ClipboardSent and ClipboardReceived count clipboard items;
	// ClipboardRefused counts received items dropped for their size, hash
	// or format.
	ClipboardSent     uint64
	ClipboardReceived uint64
	ClipboardRefused  uint64
	// ShardsExpected and ShardsReceived count a client's video shards
	// before FEC, as each frame leaves the reassembly window: the loss the
	// host's parity is sized for.
	ShardsExpected, ShardsReceived uint64
}

type sentFrame struct {
	id    uint32
	at    int64
	bytes int
	valid bool
}

// Session is one authenticated host-client stream: a QUIC control stream
// plus an AEAD-sealed UDP media socket. The host sends video, audio and
// rumble and receives input and feedback; the client the reverse.
type Session struct {
	isHost    bool
	conn      *quic.Conn
	ctrl      *quic.Stream
	ctrlOut   chan wire.Message
	id        uint64
	cfg       atomic.Pointer[wire.SessionConfig]
	shardSize int
	maxDgram  int
	identity  string
	peerFP    [32]byte
	h         Handlers
	// peerFeatures are the wire.Feature bits of the peer's Hello.
	peerFeatures uint32
	peerName     string
	peerCaps     []byte
	profile      []byte
	// refInv: both ends offered wire.FeatureRefInvalidate.
	refInv bool
	// intra marks a PyroWave stream: every frame decodes alone, so a lost
	// chunk is delivered as zeros instead of costing a keyframe.
	intra atomic.Bool

	udp      *net.UDPConn
	sockBufs SocketBuffers
	sealMu   sync.Mutex
	sealer   *Sealer
	peer     netip.AddrPort
	havePeer bool
	impair   *Impairer
	// train batches video datagrams into send-offload calls; it is
	// flushed before any other datagram goes out, so sequence numbers
	// leave in order.
	train   trainWriter
	txBuf   []byte
	pingSeq uint32
	// lastInput is the client's previous input event and when it went out,
	// sent again ahead of the next one while loss is recent.
	lastInput   wire.Input
	lastInputAt int64
	// lossAt is when the client last saw a frame miss a datagram.
	lossAt atomic.Int64

	opener   *Opener
	rxBuf    []byte
	lastFrom netip.AddrPort
	inputs   seqWindow

	videoMu   sync.Mutex
	enc       *fec.Encoder
	emitVideo func([]byte) error
	policy    *fec.Policy
	pol       policies
	pacing    Pacing
	pacer     Pacer
	// pacedID is the frame the pacer's rate was set for.
	pacedID uint32
	paced   bool

	ringMu sync.Mutex
	sent   [sentRingSize]sentFrame

	rcMu     sync.Mutex
	rc       *ratectl.Controller
	target   atomic.Int64
	keyframe atomic.Bool

	dec       *fec.Decoder
	frameBuf  []byte
	finRecv   int
	finSent   int
	finLost   bool
	finID     uint32
	hasFin    bool
	lastPLI   int64
	sentPLI   bool
	pendingFB bool

	pendingInfo   wire.VideoInfo
	hasPending    bool
	lastDelivered uint32
	delivered     bool

	firstSeen [sentRingSize]struct {
		id uint32
		at int64
	}

	clock        ClockEstimator
	pingInterval time.Duration

	stats struct {
		sent, recv, authFail, simDrop, complete, lost, recovered, pliSent, pliRecv, feedback, inputResent, inputDup, partial atomic.Uint64
		clipSent, clipRecv, clipRefused                                                                                      atomic.Uint64
	}
	shards shardCount

	clipMu    sync.Mutex
	clipOut   *quic.SendStream
	fileSlots chan struct{}

	peerState atomic.Pointer[wire.PeerState]

	// serveProbes answers a client's ProbeRequest (host only); probing is
	// set while a train goes out. probe is the client's train waiting for
	// its datagrams, and pongTap hears round trips while Ping runs.
	serveProbes bool
	probing     atomic.Bool
	probeMu     sync.Mutex
	probeSeq    uint32
	probe       atomic.Pointer[probeCollector]
	pongTap     atomic.Pointer[chan time.Duration]

	mediaUp     chan struct{}
	mediaUpOnce sync.Once
	done        chan struct{}
	closeOnce   sync.Once
	errMu       sync.Mutex
	err         error
	wg          sync.WaitGroup
}

type sessionParams struct {
	isHost       bool
	conn         *quic.Conn
	ctrl         *quic.Stream
	ready        wire.SessionReady
	maxDgram     int
	identity     string
	peerFP       [32]byte
	handlers     Handlers
	udp          *net.UDPConn
	peer         netip.AddrPort
	pingInterval time.Duration
	simLoss      float64
	rate         ratectl.Config
	path         ratectl.Path
	fecPolicy    *fec.Policy
	parity       ParityProfile
	peerFeatures uint32
	peerName     string
	peerCaps     []byte
	profile      []byte
	refInv       bool
	serveProbes  bool
}

func newSession(p sessionParams) (*Session, error) {
	tlsState := p.conn.ConnectionState().TLS
	keys, err := deriveMediaKeysV1(tlsState.ExportKeyingMaterial)
	if err != nil {
		return nil, err
	}
	sendKey, recvKey := keys.ClientToServer, keys.ServerToClient
	if p.isHost {
		sendKey, recvKey = recvKey, sendKey
	}
	sealer, err := NewSealer(sendKey)
	if err != nil {
		return nil, err
	}
	opener, err := NewOpener(recvKey)
	if err != nil {
		return nil, err
	}
	if p.pingInterval <= 0 {
		p.pingInterval = defaultPingInterval
	}
	s := &Session{
		isHost:       p.isHost,
		conn:         p.conn,
		ctrl:         p.ctrl,
		ctrlOut:      make(chan wire.Message, 64),
		id:           p.ready.SessionID,
		shardSize:    int(p.ready.ShardSize),
		maxDgram:     p.maxDgram,
		identity:     p.identity,
		peerFP:       p.peerFP,
		h:            p.handlers,
		peerFeatures: p.peerFeatures,
		fileSlots:    make(chan struct{}, 2),
		refInv:       p.refInv,
		serveProbes:  p.serveProbes,
		peerName:     p.peerName,
		peerCaps:     p.peerCaps,
		profile:      p.profile,
		udp:          p.udp,
		sealer:       sealer,
		opener:       opener,
		peer:         p.peer,
		havePeer:     p.peer.IsValid(),
		train:        newTrainWriter(p.udp),
		txBuf:        make([]byte, p.maxDgram),
		rxBuf:        make([]byte, 64<<10),
		pingInterval: p.pingInterval,
		mediaUp:      make(chan struct{}),
		done:         make(chan struct{}),
	}
	// A refusal of every size leaves the kernel's default buffers, which
	// SocketBuffers reports.
	s.sockBufs, _ = sizeSocketBuffers(s.udp)
	if p.simLoss > 0 {
		s.impair = NewImpairer(Impairment{Loss: p.simLoss, Seed: p.ready.SessionID | 1}, p.maxDgram, s.writeLocked)
	}
	s.cfg.Store(&p.ready.Config)
	s.intra.Store(p.ready.Config.Codec == wire.CodecPyroWave)
	if s.isHost {
		s.enc = fec.NewEncoder(s.shardSize, AEADHeaderLen, AEADTagLen)
		s.emitVideo = s.sendPaced
		s.pacing = DefaultPacing
		s.policy = p.fecPolicy
		if s.policy == nil {
			s.policy = fec.NewPolicy()
		}
		s.pol = newPolicies(s.policy, p.parity)
		s.rc = ratectl.New(p.rate)
		s.rc.SetPath(p.path)
		s.target.Store(int64(s.rc.TargetKbps()))
	} else {
		s.dec = fec.NewDecoder(s.shardSize, s.onFrameFinal)
	}
	return s, nil
}

func (s *Session) start() {
	if s.h.Clipboard != nil || s.h.FileStream != nil {
		s.wg.Go(s.uniAcceptLoop)
	}
	s.wg.Add(5)
	go s.recvLoop()
	go s.pingLoop()
	go s.ctrlReadLoop()
	go s.ctrlWriteLoop()
	go func() {
		defer s.wg.Done()
		select {
		case <-s.conn.Context().Done():
			s.shutdown(fmt.Errorf("transport: control connection closed: %w", context.Cause(s.conn.Context())))
		case <-s.done:
		}
	}()
}

// waitMedia blocks until the first authenticated media packet arrives.
func (s *Session) waitMedia(timeout time.Duration) error {
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-s.mediaUp:
		return nil
	case <-s.done:
		return s.Err()
	case <-t.C:
		return errors.New("transport: media path did not come up")
	}
}

func (s *Session) ID() uint64                  { return s.id }
func (s *Session) Config() wire.SessionConfig  { return *s.cfg.Load() }
func (s *Session) ShardSize() int              { return s.shardSize }
func (s *Session) MaxDatagram() int            { return s.maxDgram }
func (s *Session) PeerName() string            { return s.peerName }
func (s *Session) PeerFeatures() uint32        { return s.peerFeatures }
func (s *Session) Identity() string            { return s.identity }
func (s *Session) PeerFingerprint() [32]byte   { return s.peerFP }
func (s *Session) Clock() *ClockEstimator      { return &s.clock }
func (s *Session) RTT() time.Duration          { return s.clock.RTT() }
func (s *Session) Done() <-chan struct{}       { return s.done }
func (s *Session) RemoteControlAddr() net.Addr { return s.conn.RemoteAddr() }

// RefInvalidation reports whether both ends offered
// wire.FeatureRefInvalidate: lost frames are recovered with RefInvalidate
// and Recovery frames, not keyframes.
func (s *Session) RefInvalidation() bool { return s.refInv }

// SocketBuffers are the media socket's buffer sizes the kernel granted.
func (s *Session) SocketBuffers() SocketBuffers { return s.sockBufs }

// PeerState is the last wire.PeerState the peer sent, or the zero value.
func (s *Session) PeerState() wire.PeerState {
	if ps := s.peerState.Load(); ps != nil {
		return *ps
	}
	return wire.PeerState{}
}

// TargetBitrateKbps is the rate controller's current target (host only).
func (s *Session) TargetBitrateKbps() int { return int(s.target.Load()) }

// KeyframeRequested reports and clears a pending keyframe request, raised by
// a client PLI or by the rate controller after a lost frame (host only).
func (s *Session) KeyframeRequested() bool { return s.keyframe.Swap(false) }

// FECLoss is the smoothed pre-FEC loss estimate driving parity (host only).
func (s *Session) FECLoss() float64 {
	if s.policy == nil {
		return 0
	}
	return s.policy.Loss()
}

// SetPath applies a new path's bitrate ceiling (host only).
func (s *Session) SetPath(p ratectl.Path) {
	if s.rc == nil {
		return
	}
	s.rcMu.Lock()
	s.rc.SetPath(p)
	s.target.Store(int64(s.rc.TargetKbps()))
	s.rcMu.Unlock()
}

// SetStream moves the session to a stream settled mid-session: Config
// says what it carries from now on. On a host, the rate controller takes
// its cap and start rate (zero keeps the old ones, as for ResolveResult)
// and the parity its floors.
func (s *Session) SetStream(cfg wire.SessionConfig, startKbps, maxKbps int, parity ParityProfile) {
	s.cfg.Store(&cfg)
	s.intra.Store(cfg.Codec == wire.CodecPyroWave)
	if !s.isHost {
		return
	}
	if cfg.BitrateKbps > 0 && (maxKbps <= 0 || maxKbps > int(cfg.BitrateKbps)) {
		maxKbps = int(cfg.BitrateKbps)
	}
	s.videoMu.Lock()
	s.pol = newPolicies(s.policy, parity)
	s.videoMu.Unlock()
	s.rcMu.Lock()
	s.rc.SetLimits(maxKbps, startKbps)
	s.target.Store(int64(s.rc.TargetKbps()))
	s.rcMu.Unlock()
}

func (s *Session) Stats() SessionStats {
	out := SessionStats{
		PacketsSent:      s.stats.sent.Load(),
		PacketsReceived:  s.stats.recv.Load(),
		AuthFailures:     s.stats.authFail.Load(),
		SimulatedDrops:   s.stats.simDrop.Load(),
		FramesComplete:   s.stats.complete.Load(),
		FramesLost:       s.stats.lost.Load(),
		SlicesRecovered:  s.stats.recovered.Load(),
		PLIsSent:         s.stats.pliSent.Load(),
		PLIsReceived:     s.stats.pliRecv.Load(),
		FeedbackReceived: s.stats.feedback.Load(),
		InputResent:      s.stats.inputResent.Load(),
		InputDuplicates:  s.stats.inputDup.Load(),
		FramesPartial:    s.stats.partial.Load(),

		ClipboardSent:     s.stats.clipSent.Load(),
		ClipboardReceived: s.stats.clipRecv.Load(),
		ClipboardRefused:  s.stats.clipRefused.Load(),
	}
	out.ShardsExpected, out.ShardsReceived = s.shards.load()
	return out
}

// SendVideoFrame sends a whole encoded frame, split into info.SliceCount
// slices (the session's configured count if zero).
func (s *Session) SendVideoFrame(info wire.VideoInfo, frame []byte) error {
	if !s.isHost {
		return ErrWrongRole
	}
	if info.SliceCount == 0 {
		info.SliceCount = max(s.cfg.Load().Slices, 1)
	}
	s.videoMu.Lock()
	defer s.videoMu.Unlock()
	s.paceFrame(info, len(frame))
	_, err := s.enc.EncodeFrame(info, frame, s.policyFor(info), s.emitVideo)
	err = errors.Join(err, s.flushTrain())
	s.recordSent(info.FrameID, len(frame))
	return err
}

// SendVideoSlice sends one slice as soon as the encoder produces it, for
// sub-frame streaming. info.SliceCount must be the frame's final count.
func (s *Session) SendVideoSlice(info wire.VideoInfo, slice int, data []byte) error {
	if !s.isHost {
		return ErrWrongRole
	}
	s.videoMu.Lock()
	defer s.videoMu.Unlock()
	// The first slice stands for the frame's size.
	s.paceFrame(info, len(data)*max(int(info.SliceCount), 1))
	_, err := s.enc.EncodeSlice(info, slice, data, s.policyFor(info), s.emitVideo)
	err = errors.Join(err, s.flushTrain())
	s.recordSent(info.FrameID, len(data))
	return err
}

// SetPacing changes how video datagrams are spread over each frame's
// interval (host only); the zero Pacing sends them unpaced.
func (s *Session) SetPacing(p Pacing) {
	s.videoMu.Lock()
	s.pacing, s.paced = p, false
	s.videoMu.Unlock()
}

// paceFrame sets the pacer's rate for the frame of info, once a frame.
// Call it with videoMu held.
func (s *Session) paceFrame(info wire.VideoInfo, size int) {
	if s.paced && s.pacedID == info.FrameID {
		return
	}
	s.paced, s.pacedID = true, info.FrameID
	r := s.pacing.rate(size, info.Keyframe, int(s.cfg.Load().FPS), int(s.target.Load()))
	s.pacer.SetRate(r, s.pacing.BurstDatagrams*s.maxDgram)
}

// sendPaced seals a video datagram into the send train once the pacer
// lets it go. A train goes out before the pacer sleeps, and at the end of
// each video send call.
func (s *Session) sendPaced(pkt []byte) error {
	if until := s.pacer.Reserve(len(pkt) + AEADTagLen); until != 0 {
		if err := s.flushTrain(); err != nil {
			return err
		}
		SleepUntilMono(until)
	}
	s.sealMu.Lock()
	defer s.sealMu.Unlock()
	if !s.havePeer {
		return ErrNoPeer
	}
	sealed := s.sealer.Seal(pkt, pkt[AEADHeaderLen:])
	if s.impair != nil {
		return s.impairLocked(sealed)
	}
	n, err := s.train.add(sealed, s.peer)
	s.stats.sent.Add(uint64(n))
	return err
}

func (s *Session) flushTrain() error {
	s.sealMu.Lock()
	n, err := s.train.flush(s.peer)
	s.sealMu.Unlock()
	s.stats.sent.Add(uint64(n))
	return err
}

func (s *Session) recordSent(id uint32, n int) {
	now := Mono()
	s.ringMu.Lock()
	f := &s.sent[id%sentRingSize]
	if !f.valid || f.id != id {
		*f = sentFrame{id: id, valid: true}
	}
	f.at = now
	f.bytes += n
	s.ringMu.Unlock()
}

// FirstArrival is when the first datagram of a recent frame was read
// (client only). Call it from a media handler.
func (s *Session) FirstArrival(id uint32) int64 {
	if fs := s.firstSeen[id%sentRingSize]; fs.id == id {
		return fs.at
	}
	return 0
}

func (s *Session) lookupSent(id uint32) (sentFrame, bool) {
	s.ringMu.Lock()
	f := s.sent[id%sentRingSize]
	s.ringMu.Unlock()
	return f, f.valid && f.id == id
}

// SendAudio sends one Opus packet (host only).
func (s *Session) SendAudio(seq uint32, ts int64, opus []byte) error {
	if !s.isHost {
		return ErrWrongRole
	}
	if AEADOverhead+wire.AudioHeaderLen+len(opus) > s.maxDgram {
		return ErrTooBig
	}
	s.sealMu.Lock()
	defer s.sealMu.Unlock()
	b := s.txBuf[:AEADHeaderLen+wire.AudioHeaderLen+len(opus)]
	h := wire.AudioHeader{Seq: seq, Timestamp: ts}
	h.Put(b[AEADHeaderLen:])
	copy(b[AEADHeaderLen+wire.AudioHeaderLen:], opus)
	return s.sealAndWriteLocked(b)
}

// SendMic sends one packet of the client's microphone (client only, to a
// host with wire.FeatureMic). h.Flow is set to wire.FlowMic.
func (s *Session) SendMic(h wire.AudioHeader, payload []byte) error {
	if s.isHost {
		return ErrWrongRole
	}
	if s.peerFeatures&wire.FeatureMic == 0 {
		return ErrPeerUnsupported
	}
	if AEADOverhead+wire.AudioHeaderLen+len(payload) > s.maxDgram {
		return ErrTooBig
	}
	h.Flow = wire.FlowMic
	s.sealMu.Lock()
	defer s.sealMu.Unlock()
	b := s.txBuf[:AEADHeaderLen+wire.AudioHeaderLen+len(payload)]
	h.Put(b[AEADHeaderLen:])
	copy(b[AEADHeaderLen+wire.AudioHeaderLen:], payload)
	return s.sealAndWriteLocked(b)
}

// SendClipboard writes one clipboard item on this side's clipboard stream,
// opening it on first use, to a peer with wire.FeatureClipboard. It blocks
// until the item is handed to QUIC; video and input do not wait on it.
func (s *Session) SendClipboard(ctx context.Context, c *wire.Clip) error {
	if s.peerFeatures&wire.FeatureClipboard == 0 {
		return ErrPeerUnsupported
	}
	if len(c.Data) > wire.MaxClip {
		return wire.ErrClipTooLarge
	}
	s.clipMu.Lock()
	defer s.clipMu.Unlock()
	if s.clipOut == nil {
		str, err := s.conn.OpenUniStreamSync(ctx)
		if err != nil {
			return err
		}
		if _, err := str.Write([]byte{wire.StreamClipboard}); err != nil {
			str.CancelWrite(0)
			return err
		}
		s.clipOut = str
	}
	stop := context.AfterFunc(ctx, func() { s.clipOut.SetWriteDeadline(time.Now()) })
	err := wire.WriteClip(s.clipOut, c)
	stop()
	if err != nil {
		if !errors.Is(err, wire.ErrClipTooLarge) && !errors.Is(err, wire.ErrClipFormat) {
			// A part-written frame cannot be resumed; the next item opens
			// a new stream.
			s.clipOut.CancelWrite(0)
			s.clipOut = nil
		}
		return err
	}
	s.stats.clipSent.Add(1)
	return nil
}

func (s *Session) uniAcceptLoop() {
	ctx := s.conn.Context()
	for {
		str, err := s.conn.AcceptUniStream(ctx)
		if err != nil {
			return
		}
		s.wg.Go(func() { s.readUni(str) })
	}
}

func (s *Session) filesEnabled() bool {
	return !s.h.FilesDisabled && s.h.FileControl != nil && s.peerFeatures&wire.FeatureFileTransfer != 0
}

func (s *Session) readUni(str *quic.ReceiveStream) {
	defer str.CancelRead(0)
	_ = str.SetReadDeadline(time.Now().Add(10 * time.Second))
	var kind [1]byte
	if _, err := io.ReadFull(str, kind[:]); err != nil {
		return
	}
	switch kind[0] {
	case wire.StreamClipboard:
		if s.h.Clipboard != nil {
			_ = str.SetReadDeadline(time.Time{})
			s.readClips(str)
		}
	case wire.StreamFileTransfer:
		if !s.filesEnabled() || s.h.FileStream == nil {
			return
		}
		select {
		case s.fileSlots <- struct{}{}:
			defer func() { <-s.fileSlots }()
		default:
			return
		}
		var hdr wire.FileHeader
		if binary.Read(str, binary.BigEndian, &hdr) == nil {
			s.h.FileStream(s, hdr, str)
		}
	}
}

// SendFileStream writes one file and its digest. The receiver confirms publication separately.
func (s *Session) SendFileStream(ctx context.Context, h wire.FileHeader, r io.Reader) error {
	if !s.filesEnabled() || s.isHost {
		return ErrWrongRole
	}
	if h.DeclaredSize > wire.MaxFileBytes || h.FileIndex >= wire.MaxFiles {
		return wire.ErrTooLarge
	}
	select {
	case s.fileSlots <- struct{}{}:
		defer func() { <-s.fileSlots }()
	case <-ctx.Done():
		return ctx.Err()
	case <-s.done:
		return ErrClosed
	}
	str, err := s.conn.OpenUniStreamSync(ctx)
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { str.CancelWrite(1) })
	defer stop()
	complete := false
	defer func() {
		if !complete {
			str.CancelWrite(1)
		}
	}()
	_ = str.SetWriteDeadline(time.Now().Add(30 * time.Second))
	if _, err = str.Write([]byte{wire.StreamFileTransfer}); err != nil {
		return err
	}
	if err = binary.Write(str, binary.BigEndian, h); err != nil {
		return err
	}
	hash := sha256.New()
	buf := make([]byte, 64<<10)
	for left := h.DeclaredSize; left > 0; {
		part := buf[:min(left, uint64(len(buf)))]
		if _, err = io.ReadFull(r, part); err != nil {
			return err
		}
		_ = str.SetWriteDeadline(time.Now().Add(30 * time.Second))
		if _, err = str.Write(part); err != nil {
			return err
		}
		hash.Write(part)
		left -= uint64(len(part))
		if left > 0 {
			time.Sleep(time.Millisecond)
		}
	}
	if n, e := r.Read(buf[:1]); n != 0 || e != io.EOF {
		return errors.New("transfer source changed")
	}
	if _, err = str.Write(hash.Sum(nil)); err != nil {
		return err
	}
	complete = true
	return str.Close()
}

func (s *Session) readClips(str *quic.ReceiveStream) {
	for {
		c, err := wire.ReadClip(str, wire.MaxClip)
		switch {
		case err == nil:
			s.stats.clipRecv.Add(1)
			s.h.Clipboard(c)
		case errors.Is(err, wire.ErrClipTooLarge), errors.Is(err, wire.ErrClipHash), errors.Is(err, wire.ErrClipFormat):
			s.stats.clipRefused.Add(1)
		default:
			str.CancelRead(0)
			return
		}
	}
}

// SendRumble sends a gamepad rumble command (host only).
func (s *Session) SendRumble(r wire.Rumble) error {
	if !s.isHost {
		return ErrWrongRole
	}
	s.sealMu.Lock()
	defer s.sealMu.Unlock()
	pl := r.Put(s.txBuf[AEADHeaderLen:])
	return s.sealAndWriteLocked(s.txBuf[:AEADHeaderLen+len(pl)])
}

// SendInput sends one input event (client only). For two seconds after a
// frame missed a datagram, and when the host drops duplicate Seqs, the
// previous event goes out again just ahead of it, so one lost datagram
// does not lose an event.
func (s *Session) SendInput(in wire.Input) error {
	if s.isHost {
		return ErrWrongRole
	}
	s.sealMu.Lock()
	defer s.sealMu.Unlock()
	now := Mono()
	if loss := s.lossAt.Load(); loss != 0 && now-loss < int64(redundantInputFor) &&
		s.peerFeatures&wire.FeatureInputDedup != 0 && s.lastInputAt != 0 && now-s.lastInputAt < int64(redundantInputAge) {
		pl := s.lastInput.Put(s.txBuf[AEADHeaderLen:])
		if s.sealAndWriteLocked(s.txBuf[:AEADHeaderLen+len(pl)]) == nil {
			s.stats.inputResent.Add(1)
		}
	}
	s.lastInput, s.lastInputAt = in, now
	pl := in.Put(s.txBuf[AEADHeaderLen:])
	return s.sealAndWriteLocked(s.txBuf[:AEADHeaderLen+len(pl)])
}

func (s *Session) sealAndWriteLocked(pkt []byte) error {
	if !s.havePeer {
		return ErrNoPeer
	}
	sealed := s.sealer.Seal(pkt, pkt[AEADHeaderLen:])
	if s.impair != nil {
		return s.impairLocked(sealed)
	}
	return s.writeLocked(sealed)
}

func (s *Session) impairLocked(sealed []byte) error {
	before := s.impair.Dropped
	err := s.impair.Send(sealed)
	if s.impair.Dropped != before {
		s.stats.simDrop.Add(1)
	}
	return err
}

func (s *Session) writeLocked(sealed []byte) error {
	n, err := s.train.flush(s.peer)
	s.stats.sent.Add(uint64(n))
	if err != nil {
		return err
	}
	if _, err := s.udp.WriteToUDPAddrPort(sealed, s.peer); err != nil {
		return err
	}
	s.stats.sent.Add(1)
	return nil
}

// SendControl queues a control message. It does not block.
func (s *Session) SendControl(m wire.Message) error {
	if m.Type() >= wire.MsgFileOffer && m.Type() <= wire.MsgFileCancel && !s.filesEnabled() {
		return ErrWrongRole
	}
	select {
	case <-s.done:
		return ErrClosed
	default:
	}
	select {
	case s.ctrlOut <- m:
		return nil
	default:
		return ErrControlBacklog
	}
}

// recvLoop reads, opens and handles every media datagram on one goroutine
// (on macOS and Windows its own thread at a raised class; see rawReader):
// input reaches its handler, and a video shard the FEC decoder, with no
// hand-off to another goroutine.
func (s *Session) recvLoop() {
	defer s.wg.Done()
	read := newMediaReader(s.udp)
	for {
		n, from, err := read(s.rxBuf)
		if err != nil {
			select {
			case <-s.done:
				return
			default:
			}
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		plain, err := s.opener.Open(s.rxBuf[:n])
		if err != nil || len(plain) == 0 {
			s.stats.authFail.Add(1)
			continue
		}
		s.stats.recv.Add(1)
		if s.isHost && from != s.lastFrom {
			s.lastFrom = from
			s.sealMu.Lock()
			s.peer, s.havePeer = from, true
			s.sealMu.Unlock()
		}
		if s.isHost {
			s.markMediaUp()
		}
		s.handleMedia(plain, Mono())
	}
}

func (s *Session) markMediaUp() {
	s.mediaUpOnce.Do(func() { close(s.mediaUp) })
}

func (s *Session) handleMedia(plain []byte, now int64) {
	switch plain[0] {
	case wire.KindPing:
		var p wire.Ping
		if p.Parse(plain) == nil {
			s.sealMu.Lock()
			pong := wire.Pong{Seq: p.Seq, T0: p.T0, T1: now, T2: Mono()}
			pl := pong.Put(s.txBuf[AEADHeaderLen:])
			_ = s.sealAndWriteLocked(s.txBuf[:AEADHeaderLen+len(pl)])
			s.sealMu.Unlock()
		}
	case wire.KindPong:
		var p wire.Pong
		if p.Parse(plain) == nil {
			s.clock.Add(p, now)
			s.markMediaUp()
			if tap := s.pongTap.Load(); tap != nil {
				select {
				case *tap <- time.Duration((now - p.T0) - (p.T2 - p.T1)):
				default:
				}
			}
		}
	case wire.KindProbe:
		var h wire.ProbeHeader
		if c := s.probe.Load(); c != nil && !s.isHost && h.Parse(plain) == nil {
			c.record(h, now)
		}
	case wire.KindVideo:
		if !s.isHost {
			s.handleVideo(plain, now)
		}
	case wire.KindFeedback:
		var fb wire.Feedback
		if s.isHost && fb.Parse(plain) == nil {
			s.handleFeedback(fb, now)
		}
	case wire.KindAudio:
		h, payload, err := wire.ParseAudio(plain)
		switch {
		case err != nil:
		case !s.isHost && h.Flow == wire.FlowDesktop && s.h.Audio != nil:
			s.h.Audio(h, payload)
		case s.isHost && h.Flow == wire.FlowMic && s.h.Mic != nil:
			s.h.Mic(h, payload)
		}
	case wire.KindInput:
		var in wire.Input
		if !s.isHost || s.h.Input == nil || in.Parse(plain) != nil {
			return
		}
		if s.inputs.seen(in.Seq) {
			s.stats.inputDup.Add(1)
			return
		}
		s.h.Input(s, in)
	case wire.KindRumble:
		var r wire.Rumble
		if !s.isHost && s.h.Rumble != nil && r.Parse(plain) == nil {
			s.h.Rumble(r)
		}
	}
}

func (s *Session) handleVideo(plain []byte, now int64) {
	res, err := s.dec.Push(plain)
	if err != nil {
		return
	}
	if fs := &s.firstSeen[res.Info.FrameID%sentRingSize]; fs.id != res.Info.FrameID || fs.at == 0 {
		fs.id, fs.at = res.Info.FrameID, now
	}
	if s.intra.Load() {
		if s.hasPending && newerID(res.Info.FrameID, s.pendingInfo.FrameID) {
			s.deliverPartial(s.pendingInfo)
		}
		if !s.hasPending || newerID(res.Info.FrameID, s.pendingInfo.FrameID) {
			s.pendingInfo, s.hasPending = res.Info, true
		}
	}
	if res.SliceReady && s.h.VideoSlice != nil {
		s.h.VideoSlice(VideoSlice{
			Info:      res.Info,
			Index:     res.SliceIndex,
			Data:      s.dec.Slice(res.Info.FrameID, res.SliceIndex),
			Recovered: res.Recovered,
		})
	}
	if !res.FrameComplete {
		if s.pendingFB {
			s.sendFeedback(wire.Feedback{FrameID: s.finID})
		}
		return
	}
	s.stats.complete.Add(1)
	late := false
	if s.intra.Load() {
		late = s.delivered && !newerID(res.Info.FrameID, s.lastDelivered)
		if !late {
			s.lastDelivered, s.delivered = res.Info.FrameID, true
		}
	}
	if s.h.VideoFrame != nil && !late {
		var ok bool
		s.frameBuf, ok = s.dec.AppendFrame(s.frameBuf[:0], res.Info.FrameID)
		if ok {
			s.h.VideoFrame(res.Info, s.frameBuf)
		}
	}
	s.sendFeedback(wire.Feedback{FrameID: res.Info.FrameID, ArrivalTS: now, Bytes: uint32(res.FrameBytes)})
}

// onFrameFinal runs inside Decoder.Push when a frame leaves the window. Its
// shard counts accumulate until the next feedback; a lost frame also sends
// a rate-limited PLI and forces feedback out on the next video packet, so
// the host hears about loss even when no frame completes.
func (s *Session) onFrameFinal(st fec.FrameStats) {
	s.finRecv += st.RecvShards
	s.finSent += st.SentShards
	s.finID = st.FrameID
	s.hasFin = true
	s.stats.recovered.Add(uint64(st.SlicesRecovered))
	s.shards.add(uint64(st.SentShards), uint64(min(st.RecvShards, st.SentShards)))
	if st.RecvShards < st.SentShards {
		s.lossAt.Store(Mono())
	}
	if st.Complete {
		return
	}
	s.finLost = true
	s.pendingFB = true
	s.stats.lost.Add(1)
	if s.intra.Load() || s.refInv {
		// An intra frame loses nothing past itself; with reference
		// invalidation the application asks for the frame itself.
		return
	}
	now := Mono()
	gap := max(int64(minPLIInterval), 2*int64(s.clock.RTT()))
	if !s.sentPLI || now-s.lastPLI >= gap {
		if s.SendControl(&wire.PLI{}) == nil {
			s.sentPLI = true
			s.lastPLI = now
			s.stats.pliSent.Add(1)
		}
	}
}

func (s *Session) sendFeedback(fb wire.Feedback) {
	if s.hasFin {
		fb.HasFinal = true
		fb.FinalOK = !s.finLost
		fb.FinalFrameID = s.finID
		fb.FinalRecv = uint16(min(s.finRecv, 0xffff))
		fb.FinalSent = uint16(min(s.finSent, 0xffff))
		s.finRecv, s.finSent, s.finLost, s.hasFin = 0, 0, false, false
	}
	s.pendingFB = false
	s.sealMu.Lock()
	pl := fb.Put(s.txBuf[AEADHeaderLen:])
	_ = s.sealAndWriteLocked(s.txBuf[:AEADHeaderLen+len(pl)])
	s.sealMu.Unlock()
}

func (s *Session) handleFeedback(fb wire.Feedback, now int64) {
	s.stats.feedback.Add(1)
	a := ratectl.Ack{Now: now, RTT: s.clock.RTT(), Loss: -1, Bytes: int(fb.Bytes)}
	if fb.ArrivalTS != 0 {
		if sent, ok := s.lookupSent(fb.FrameID); ok {
			a.SendTS, a.ArrivalTS = sent.at, fb.ArrivalTS
		}
	}
	if fb.HasFinal && fb.FinalSent > 0 {
		s.policy.Observe(int(fb.FinalRecv), int(fb.FinalSent))
		a.Loss = 1 - float64(min(fb.FinalRecv, fb.FinalSent))/float64(fb.FinalSent)
		a.FrameLost = !fb.FinalOK
	}
	s.rcMu.Lock()
	d := s.rc.Update(a)
	s.rcMu.Unlock()
	s.target.Store(int64(d.TargetKbps))
	if d.RequestKeyframe && !s.refInv {
		s.keyframe.Store(true)
	}
}

func (s *Session) pingLoop() {
	defer s.wg.Done()
	t := time.NewTicker(probeInterval)
	defer t.Stop()
	fast := true
	for {
		select {
		case <-s.done:
			return
		case <-t.C:
		}
		if fast {
			select {
			case <-s.mediaUp:
				fast = false
				t.Reset(s.pingInterval)
			default:
			}
		}
		s.sealMu.Lock()
		if s.havePeer {
			s.pingSeq++
			p := wire.Ping{Seq: s.pingSeq, T0: Mono()}
			pl := p.Put(s.txBuf[AEADHeaderLen:])
			_ = s.sealAndWriteLocked(s.txBuf[:AEADHeaderLen+len(pl)])
		}
		s.sealMu.Unlock()
	}
}

func (s *Session) ctrlReadLoop() {
	defer s.wg.Done()
	for {
		m, err := wire.ReadMessage(s.ctrl)
		if err != nil {
			s.shutdown(fmt.Errorf("transport: control stream: %w", err))
			return
		}
		switch m := m.(type) {
		case *wire.FileOffer, *wire.FileDecision, *wire.FileProgress, *wire.FileCancel:
			if s.filesEnabled() {
				s.h.FileControl(s, m)
			}
			continue
		case *wire.InputState:
			if s.isHost && s.peerFeatures&wire.FeatureInputSync != 0 && s.h.InputState != nil {
				s.h.InputState(s, m)
			}
			continue
		case *wire.PLI:
			s.stats.pliRecv.Add(1)
			if s.isHost {
				s.keyframe.Store(true)
			}
		case *wire.PeerState:
			s.peerState.Store(m)
		case *wire.ProbeRequest:
			if s.isHost && s.serveProbes {
				s.serveProbe(m)
			}
			continue
		case *wire.ProbeDone:
			if !s.isHost {
				s.onProbeDone(m)
			}
			continue
		case *wire.Goodbye:
			if s.h.Control != nil {
				s.h.Control(m)
			}
			s.shutdown(fmt.Errorf("transport: peer said goodbye (%d): %s", m.Reason, m.Message))
			return
		}
		if s.h.Control != nil {
			s.h.Control(m)
		}
	}
}

func (s *Session) ctrlWriteLoop() {
	defer s.wg.Done()
	for {
		select {
		case <-s.done:
			return
		case m := <-s.ctrlOut:
			if err := wire.WriteMessage(s.ctrl, m); err != nil {
				s.shutdown(fmt.Errorf("transport: control write: %w", err))
				return
			}
			if bye, ok := m.(*wire.Goodbye); ok {
				// QUIC close can discard queued stream bytes. Give a reasoned
				// goodbye time to reach the peer and trigger its own close.
				if bye.Message != "" {
					select {
					case <-s.done:
						return
					case <-time.After(250 * time.Millisecond):
					}
				}
				s.shutdown(ErrClosed)
				return
			}
		}
	}
}

func (s *Session) shutdown(err error) {
	s.closeOnce.Do(func() {
		s.errMu.Lock()
		s.err = err
		s.errMu.Unlock()
		close(s.done)
		_ = s.conn.CloseWithError(0, "")
		_ = s.udp.Close()
	})
}

// ClosedByPeer reports whether err, a session's Err, is the peer closing
// the session on purpose. A goodbye can be lost with the close that
// follows it, which still tells an orderly end from a lost connection.
func ClosedByPeer(err error) bool {
	var ae *quic.ApplicationError
	return errors.As(err, &ae) && ae.Remote && ae.ErrorCode == 0
}

// Err is why the session ended, or nil while it runs.
func (s *Session) Err() error {
	s.errMu.Lock()
	defer s.errMu.Unlock()
	return s.err
}

// Close says goodbye to the peer, tears the session down and waits for its
// goroutines.
func (s *Session) Close() error {
	if s.SendControl(&wire.Goodbye{Reason: wire.GoodbyeNormal}) == nil {
		select {
		case <-s.done:
		case <-time.After(time.Second):
		}
	}
	s.shutdown(ErrClosed)
	s.wg.Wait()
	return nil
}
