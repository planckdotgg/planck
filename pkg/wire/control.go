// Package wire defines Planck protocol v1: control messages carried as
// length-prefixed frames on the QUIC control stream, and the plaintext
// layouts of media datagrams carried over AEAD-sealed UDP.
package wire

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Version is the protocol version exchanged in Hello.
const Version = 1

// MaxControlLen bounds a control frame body, including its type byte.
const MaxControlLen = 1 << 16

const maxString = 1024

var (
	ErrTooLarge   = errors.New("wire: control message too large")
	ErrMalformed  = errors.New("wire: malformed message")
	ErrUnknownMsg = errors.New("wire: unknown message type")
)

type MsgType uint8

const (
	MsgHello MsgType = iota + 1
	MsgAuthRequest
	MsgAuthResponse
	MsgSessionConfig
	MsgSessionReady
	MsgPLI
	MsgRefInvalidate
	MsgStatsReport
	MsgGoodbye
	// MsgCapabilities goes both ways, once, right after AuthOK.
	MsgCapabilities MsgType = 10
	// MsgProfile goes host to client, right after SessionReady, and again
	// when a Resize changed the stream.
	MsgProfile MsgType = 11
	// MsgResize goes client to host, only to a host whose Hello carries
	// FeatureResize.
	MsgResize MsgType = 12
	// MsgPeerState goes both ways, to a peer with FeaturePeerState, at the
	// start of a session and whenever it changes.
	MsgPeerState MsgType = 13
	// MsgHostStats goes host to client, in answer to each StatsReport,
	// only to a client whose Hello carries FeatureHostStats.
	MsgHostStats MsgType = 16
	// MsgCursorState goes host to client, only to a client whose Hello
	// carries FeatureCursorState: at the start of a stream and whenever the
	// host's cursor shows, hides, or is captured or let go.
	MsgCursorState MsgType = 17
	// MsgStream goes host to client, only to a client whose Hello carries
	// FeatureStreamSwitch, when a Resize settled a new stream.
	MsgStream MsgType = 18
	// MsgCursorShape goes host to client, only to a client whose Hello
	// carries FeatureCursorShape: as a stream starts and whenever the
	// host's cursor changes shape.
	MsgCursorShape MsgType = 19
	// MsgSwitchDisplay goes client to host, only to a host whose Hello
	// carries FeatureSwitchDisplay, from a client with FeatureStreamSwitch.
	MsgSwitchDisplay MsgType = 20
	// MsgDisplayPhase goes client to host, only to a host whose Hello
	// carries FeatureDisplayPhase, a few times a second while pictures
	// reach the screen.
	MsgDisplayPhase MsgType = 21
)

// Message is a control-stream message. The set is closed: only types in this
// package implement it.
type Message interface {
	Type() MsgType
	appendBody(b []byte) []byte
	decodeBody(d *decoder)
}

type Role uint8

const (
	RoleHost Role = iota + 1
	RoleClient
)

type Hello struct {
	Version  uint16
	Role     Role
	Name     string
	Features uint32
}

// Hello feature bits. A peer that does not know a bit ignores it, so
// either side may set one without breaking an older peer.
const (
	// FeatureLANDatagram, from a client, says its route to the host is a
	// LAN interface with a 1500-byte MTU: the host may then use
	// MaxLANDatagram for the session.
	FeatureLANDatagram uint32 = 1 << 0
	// FeatureInputDedup, from a host, says it drops input events whose Seq
	// it has seen, so the client may send redundant copies.
	FeatureInputDedup uint32 = 1 << 1
	// FeatureCapabilities says the peer sends and reads Capabilities and
	// Profile. Both Hellos must carry it before either message is sent.
	FeatureCapabilities uint32 = 1 << 2
	// FeatureResize, from a host, says it takes Resize: a stream on a
	// virtual display follows the client's window size.
	FeatureResize uint32 = 1 << 3
	// FeaturePeerState says the peer reads PeerState. A peer sends it only
	// to a peer whose Hello carries this bit.
	FeaturePeerState uint32 = 1 << 4
	// FeatureMic, from a host, says it accepts the client's microphone as
	// FlowMic audio datagrams.
	FeatureMic uint32 = 1 << 5
	// FeatureClipboard says the peer reads clipboard streams.
	FeatureClipboard uint32 = 1 << 6
	// FeatureHostStats, from a client, says it reads HostStats.
	FeatureHostStats uint32 = 1 << 8
	// FeatureCursorState, from a client, says it reads CursorState.
	FeatureCursorState uint32 = 1 << 9
	// FeatureStreamSwitch, from a client, says it follows a stream whose
	// codec, format or size changes mid-session: the host announces each
	// new stream in a Stream message and tags its frames with the epoch.
	FeatureStreamSwitch uint32 = 1 << 10
	// FeatureResizeDisplay, from a host, says its Resize handler reads
	// Resize.Display. A client sends Display only to such a host: an
	// older one refuses the longer message.
	FeatureResizeDisplay uint32 = 1 << 11
	// FeatureCursorShape, from a client, says it reads CursorShape.
	FeatureCursorShape uint32 = 1 << 12
	// FeatureSwitchDisplay, from a host, says it takes SwitchDisplay: it
	// moves the stream to another of its displays and announces it in a
	// Stream message.
	FeatureSwitchDisplay uint32 = 1 << 13
	// FeatureRefInvalidate, offered by both ends, says a client that loses
	// a frame sends RefInvalidate instead of PLI and skips frames up to
	// the host's next Recovery frame (or keyframe), and the host answers
	// it so; neither end then turns a lost frame into a keyframe request.
	FeatureRefInvalidate uint32 = 1 << 14
	// FeatureRefInvalidateThrough, from a host, says it reads
	// RefInvalidate.Through. A client sends Through only to such a host:
	// an older one refuses the longer message.
	FeatureRefInvalidateThrough uint32 = 1 << 15
	// FeatureDisplayPhase, from a host, says it reads DisplayPhase.
	FeatureDisplayPhase uint32 = 1 << 16
	FeatureFileTransfer uint32 = 1 << 20
	// FeatureFilesDisabled distinguishes a host policy refusal from an old peer
	// without authorizing any file control frames or streams.
	FeatureFilesDisabled uint32 = 1 << 21
)

type AuthMethod uint8

const (
	// AuthPaired: the client's certificate fingerprint was stored at pairing.
	AuthPaired AuthMethod = iota + 1
	// AuthPIN: first pairing; PINProof binds a shared PIN to this TLS session.
	AuthPIN
	// AuthTailscale: the host resolves the client's identity with Tailscale WhoIs.
	AuthTailscale
)

type AuthRequest struct {
	Method     AuthMethod
	DeviceName string
	PINProof   [32]byte
}

type AuthStatus uint8

const (
	AuthOK AuthStatus = iota + 1
	AuthDenied
	AuthPINRequired
)

type AuthResponse struct {
	Status   AuthStatus
	Identity string
	// PINProof is the host's proof of the PIN for AuthPIN, so the client
	// also detects a host that does not know it.
	PINProof [32]byte
	Message  string
}

type Codec uint8

const (
	CodecH264 Codec = iota + 1
	CodecHEVC
	CodecAV1
	// CodecPyroWave is only sent when both Hellos carry FeatureCapabilities.
	CodecPyroWave
)

type Chroma uint8

const (
	Chroma420 Chroma = iota + 1
	Chroma444
)

type SessionConfig struct {
	Codec           Codec
	Chroma          Chroma
	Width           uint16
	Height          uint16
	FPS             uint16
	BitrateKbps     uint32
	Slices          uint8
	SubFrame        bool
	AudioSampleRate uint32
	AudioChannels   uint8
}

type SessionReady struct {
	SessionID uint64
	MediaPort uint16
	// ShardSize is the video FEC shard payload size for this session.
	ShardSize uint16
	Config    SessionConfig
}

// PLI asks the host for a keyframe.
type PLI struct{}

// RefInvalidate tells the host that FrameID and every later frame are
// unusable as references, so it can recover with a non-IDR frame.
// Through, when after FrameID, is the last frame the client lost in this
// gap; otherwise the gap is FrameID alone. Through 0 is unset, so a gap
// cannot end at frame 0: legacy peers send no Through at all, and a 4-byte
// body must not read as a wrapped range for a FrameID past 1<<31.
type RefInvalidate struct {
	FrameID, Through uint32
}

// Last is the last frame of the gap.
func (m *RefInvalidate) Last() uint32 {
	if m.Through != 0 && int32(m.Through-m.FrameID) > 0 {
		return m.Through
	}
	return m.FrameID
}

type StatsReport struct {
	RTTMicros       uint32
	JitterMicros    uint32
	LossPermille    uint16
	FramesReceived  uint32
	FramesDropped   uint32
	FramesRecovered uint32
	DecodeMicros    uint32
	ReceivedKbps    uint32
}

// MaxCapsJSON bounds the JSON in Capabilities and Profile.
const MaxCapsJSON = 48 << 10

// Capabilities carries JSON: pkg/defaults HostCapabilities from the host;
// from the client, {"v":1,"client":ClientCapabilities,"route":RouteInfo,"overrides":UserOverrides}.
// pkg/wire treats it as opaque, so the JSON schema can grow without a
// protocol bump.
type Capabilities struct {
	Role Role
	JSON []byte
}

// Profile carries the host's pkg/defaults ResolvedProfile as JSON, for the
// client UI and player.
type Profile struct {
	JSON []byte
}

// Stream announces the stream a Resize settled: Profile is its pkg/defaults
// ResolvedProfile as JSON, and every video frame of it carries Epoch.
type Stream struct {
	Epoch   uint8
	Profile []byte
}

// Resize asks the host to stream at the client window's new size, in
// pixels. The host answers with a Profile once the stream changed, or
// keeps the stream as it is.
type Resize struct {
	Width, Height uint16
	// Display is the client display the window is on now, when Width is
	// set; else the display offered at the start holds.
	Display ResizeDisplay
}

// ResizeDisplay is a client display: its size in pixels, backing scale
// in thousandths, refresh range and HDR.
type ResizeDisplay struct {
	Width, Height uint16
	ScaleMilli    uint16
	MaxHz, MinHz  uint16
	HDR           bool
}

// SwitchDisplay asks the host to stream its display with this ID, one of
// the HostCapabilities displays. The host answers with a Stream once the
// stream moved, and ignores an ID it does not have.
type SwitchDisplay struct {
	DisplayID string
}

// PeerState is what one side does with the session's optional flows.
type PeerState struct {
	// ClipboardSend: this side sends its clipboard changes.
	ClipboardSend bool
	// ClipboardRecv: this side applies the peer's clipboard items.
	ClipboardRecv bool
	// MicDevice, from a host, is the virtual input device the client's
	// microphone plays into; empty when it has none, and MicHint says why.
	MicDevice string
	MicHint   string
}

// HostStats are the host's stage times the client cannot see in the
// video headers, which time a frame from its capture time: the p50 over
// the last frames of capture, from the system presenting a picture to the
// host acquiring it, and of encode, from acquiring it to the encoder
// finishing it.
type HostStats struct {
	CaptureMicros uint32
	EncodeMicros  uint32
}

// CursorState is the host's system cursor. Neither capture path draws the
// cursor into the picture, so the client's own cursor stands in for a
// Visible one, drawn as the CursorShape a host sends.
type CursorState struct {
	Visible bool
	// Captured is set while an app holds the mouse, as a game does: it
	// confines the cursor to less than the desktop, or warps it back. A
	// cursor hidden alone, as over a playing video, is not captured.
	Captured bool
	// HasPos says X and Y hold the cursor's place on the streamed display,
	// from 0 at its left or top edge to 65535 at its right or bottom edge.
	HasPos bool
	X, Y   uint16
}

const (
	cursorVisible = 1 << iota
	cursorCaptured
	cursorHasPos
)

type GoodbyeReason uint8

const (
	GoodbyeNormal GoodbyeReason = iota + 1
	GoodbyeAuthFailed
	GoodbyeProtocolError
	GoodbyeTimeout
)

type Goodbye struct {
	Reason  GoodbyeReason
	Message string
}

func (*Hello) Type() MsgType         { return MsgHello }
func (*AuthRequest) Type() MsgType   { return MsgAuthRequest }
func (*AuthResponse) Type() MsgType  { return MsgAuthResponse }
func (*SessionConfig) Type() MsgType { return MsgSessionConfig }
func (*SessionReady) Type() MsgType  { return MsgSessionReady }
func (*PLI) Type() MsgType           { return MsgPLI }
func (*RefInvalidate) Type() MsgType { return MsgRefInvalidate }
func (*StatsReport) Type() MsgType   { return MsgStatsReport }
func (*Goodbye) Type() MsgType       { return MsgGoodbye }
func (*Capabilities) Type() MsgType  { return MsgCapabilities }
func (*Profile) Type() MsgType       { return MsgProfile }
func (*Resize) Type() MsgType        { return MsgResize }
func (*PeerState) Type() MsgType     { return MsgPeerState }
func (*HostStats) Type() MsgType     { return MsgHostStats }
func (*CursorState) Type() MsgType   { return MsgCursorState }
func (*Stream) Type() MsgType        { return MsgStream }
func (*SwitchDisplay) Type() MsgType { return MsgSwitchDisplay }

func (m *Hello) appendBody(b []byte) []byte {
	b = binary.BigEndian.AppendUint16(b, m.Version)
	b = append(b, byte(m.Role))
	b = appendString(b, m.Name)
	return binary.BigEndian.AppendUint32(b, m.Features)
}

func (m *Hello) decodeBody(d *decoder) {
	m.Version = d.u16()
	m.Role = Role(d.u8())
	m.Name = d.str()
	m.Features = d.u32()
}

func (m *AuthRequest) appendBody(b []byte) []byte {
	b = append(b, byte(m.Method))
	b = appendString(b, m.DeviceName)
	return append(b, m.PINProof[:]...)
}

func (m *AuthRequest) decodeBody(d *decoder) {
	m.Method = AuthMethod(d.u8())
	m.DeviceName = d.str()
	d.bytes(m.PINProof[:])
}

func (m *AuthResponse) appendBody(b []byte) []byte {
	b = append(b, byte(m.Status))
	b = appendString(b, m.Identity)
	b = append(b, m.PINProof[:]...)
	return appendString(b, m.Message)
}

func (m *AuthResponse) decodeBody(d *decoder) {
	m.Status = AuthStatus(d.u8())
	m.Identity = d.str()
	d.bytes(m.PINProof[:])
	m.Message = d.str()
}

func (m *SessionConfig) appendBody(b []byte) []byte {
	b = append(b, byte(m.Codec), byte(m.Chroma))
	b = binary.BigEndian.AppendUint16(b, m.Width)
	b = binary.BigEndian.AppendUint16(b, m.Height)
	b = binary.BigEndian.AppendUint16(b, m.FPS)
	b = binary.BigEndian.AppendUint32(b, m.BitrateKbps)
	b = append(b, m.Slices, boolByte(m.SubFrame))
	b = binary.BigEndian.AppendUint32(b, m.AudioSampleRate)
	return append(b, m.AudioChannels)
}

func (m *SessionConfig) decodeBody(d *decoder) {
	m.Codec = Codec(d.u8())
	m.Chroma = Chroma(d.u8())
	m.Width = d.u16()
	m.Height = d.u16()
	m.FPS = d.u16()
	m.BitrateKbps = d.u32()
	m.Slices = d.u8()
	m.SubFrame = d.boolean()
	m.AudioSampleRate = d.u32()
	m.AudioChannels = d.u8()
}

func (m *SessionReady) appendBody(b []byte) []byte {
	b = binary.BigEndian.AppendUint64(b, m.SessionID)
	b = binary.BigEndian.AppendUint16(b, m.MediaPort)
	b = binary.BigEndian.AppendUint16(b, m.ShardSize)
	return m.Config.appendBody(b)
}

func (m *SessionReady) decodeBody(d *decoder) {
	m.SessionID = d.u64()
	m.MediaPort = d.u16()
	m.ShardSize = d.u16()
	m.Config.decodeBody(d)
}

func (*PLI) appendBody(b []byte) []byte { return b }
func (*PLI) decodeBody(*decoder)        {}

func (m *RefInvalidate) appendBody(b []byte) []byte {
	b = binary.BigEndian.AppendUint32(b, m.FrameID)
	if m.Last() != m.FrameID {
		b = binary.BigEndian.AppendUint32(b, m.Through)
	}
	return b
}

func (m *RefInvalidate) decodeBody(d *decoder) {
	m.FrameID = d.u32()
	if len(d.b) == 0 {
		return
	}
	m.Through = d.u32()
	if m.Last() == m.FrameID {
		d.bad = true
	}
}

func (m *StatsReport) appendBody(b []byte) []byte {
	b = binary.BigEndian.AppendUint32(b, m.RTTMicros)
	b = binary.BigEndian.AppendUint32(b, m.JitterMicros)
	b = binary.BigEndian.AppendUint16(b, m.LossPermille)
	b = binary.BigEndian.AppendUint32(b, m.FramesReceived)
	b = binary.BigEndian.AppendUint32(b, m.FramesDropped)
	b = binary.BigEndian.AppendUint32(b, m.FramesRecovered)
	b = binary.BigEndian.AppendUint32(b, m.DecodeMicros)
	return binary.BigEndian.AppendUint32(b, m.ReceivedKbps)
}

func (m *StatsReport) decodeBody(d *decoder) {
	m.RTTMicros = d.u32()
	m.JitterMicros = d.u32()
	m.LossPermille = d.u16()
	m.FramesReceived = d.u32()
	m.FramesDropped = d.u32()
	m.FramesRecovered = d.u32()
	m.DecodeMicros = d.u32()
	m.ReceivedKbps = d.u32()
}

func (m *Goodbye) appendBody(b []byte) []byte {
	b = append(b, byte(m.Reason))
	return appendString(b, m.Message)
}

func (m *Goodbye) decodeBody(d *decoder) {
	m.Reason = GoodbyeReason(d.u8())
	m.Message = d.str()
}

func (m *Capabilities) appendBody(b []byte) []byte {
	return appendJSON(append(b, byte(m.Role)), m.JSON)
}

func (m *Capabilities) decodeBody(d *decoder) {
	m.Role = Role(d.u8())
	m.JSON = d.json()
}

func (m *Capabilities) bodyTooLarge() bool { return len(m.JSON) > MaxCapsJSON }

func (m *Profile) appendBody(b []byte) []byte { return appendJSON(b, m.JSON) }
func (m *Profile) decodeBody(d *decoder)      { m.JSON = d.json() }
func (m *Profile) bodyTooLarge() bool         { return len(m.JSON) > MaxCapsJSON }

func (m *Stream) appendBody(b []byte) []byte { return appendJSON(append(b, m.Epoch), m.Profile) }
func (m *Stream) bodyTooLarge() bool         { return len(m.Profile) > MaxCapsJSON }

func (m *Stream) decodeBody(d *decoder) {
	m.Epoch = d.u8()
	m.Profile = d.json()
}

func (m *Resize) appendBody(b []byte) []byte {
	b = binary.BigEndian.AppendUint16(b, m.Width)
	b = binary.BigEndian.AppendUint16(b, m.Height)
	if m.Display.Width == 0 {
		return b
	}
	for _, v := range []uint16{m.Display.Width, m.Display.Height, m.Display.ScaleMilli, m.Display.MaxHz, m.Display.MinHz} {
		b = binary.BigEndian.AppendUint16(b, v)
	}
	return append(b, boolByte(m.Display.HDR))
}

func (m *Resize) decodeBody(d *decoder) {
	m.Width = d.u16()
	m.Height = d.u16()
	if len(d.b) == 0 {
		return
	}
	m.Display = ResizeDisplay{Width: d.u16(), Height: d.u16(), ScaleMilli: d.u16(), MaxHz: d.u16(), MinHz: d.u16(), HDR: d.boolean()}
	if m.Display.Width == 0 {
		d.bad = true
	}
}

func (m *SwitchDisplay) appendBody(b []byte) []byte { return appendString(b, m.DisplayID) }

func (m *SwitchDisplay) decodeBody(d *decoder) {
	m.DisplayID = d.str()
	if m.DisplayID == "" {
		d.bad = true
	}
}

func (m *PeerState) appendBody(b []byte) []byte {
	b = append(b, boolByte(m.ClipboardSend), boolByte(m.ClipboardRecv))
	b = appendString(b, m.MicDevice)
	return appendString(b, m.MicHint)
}

func (m *PeerState) decodeBody(d *decoder) {
	m.ClipboardSend = d.boolean()
	m.ClipboardRecv = d.boolean()
	m.MicDevice = d.str()
	m.MicHint = d.str()
}

func (m *HostStats) appendBody(b []byte) []byte {
	b = binary.BigEndian.AppendUint32(b, m.CaptureMicros)
	return binary.BigEndian.AppendUint32(b, m.EncodeMicros)
}

func (m *HostStats) decodeBody(d *decoder) {
	m.CaptureMicros = d.u32()
	m.EncodeMicros = d.u32()
}

func (m *CursorState) appendBody(b []byte) []byte {
	var f byte
	if m.Visible {
		f |= cursorVisible
	}
	if m.Captured {
		f |= cursorCaptured
	}
	if m.HasPos {
		f |= cursorHasPos
	}
	b = append(b, f)
	b = binary.BigEndian.AppendUint16(b, m.X)
	return binary.BigEndian.AppendUint16(b, m.Y)
}

// decodeBody ignores flag bits it does not know, which a later host may
// set.
func (m *CursorState) decodeBody(d *decoder) {
	f := d.u8()
	m.Visible, m.Captured, m.HasPos = f&cursorVisible != 0, f&cursorCaptured != 0, f&cursorHasPos != 0
	m.X = d.u16()
	m.Y = d.u16()
}

func appendJSON(b, js []byte) []byte {
	b = binary.BigEndian.AppendUint32(b, uint32(len(js)))
	return append(b, js...)
}

// AppendMessage appends m as a control frame: a 32-bit big-endian length,
// then the type byte and the body.
func AppendMessage(b []byte, m Message) ([]byte, error) {
	if l, ok := m.(interface{ bodyTooLarge() bool }); ok && l.bodyTooLarge() {
		return b, ErrTooLarge
	}
	start := len(b)
	b = append(b, 0, 0, 0, 0, byte(m.Type()))
	b = m.appendBody(b)
	n := len(b) - start - 4
	if n > MaxControlLen {
		return b[:start], ErrTooLarge
	}
	binary.BigEndian.PutUint32(b[start:], uint32(n))
	return b, nil
}

// WriteMessage writes m as one control frame.
func WriteMessage(w io.Writer, m Message) error {
	b, err := AppendMessage(make([]byte, 0, 64), m)
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

// ReadMessage reads one control frame.
func ReadMessage(r io.Reader) (Message, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n == 0 {
		return nil, ErrMalformed
	}
	if n > MaxControlLen {
		return nil, ErrTooLarge
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	return DecodeMessage(body)
}

// DecodeMessage decodes a frame body: the type byte and the message fields.
// Trailing bytes are rejected so a frame has exactly one encoding.
func DecodeMessage(body []byte) (Message, error) {
	if len(body) == 0 {
		return nil, ErrMalformed
	}
	m := newMessage(MsgType(body[0]))
	if m == nil {
		return nil, fmt.Errorf("%w: %d", ErrUnknownMsg, body[0])
	}
	d := decoder{b: body[1:]}
	m.decodeBody(&d)
	if d.tooLarge {
		return nil, ErrTooLarge
	}
	if d.bad || len(d.b) != 0 {
		return nil, ErrMalformed
	}
	return m, nil
}

func newMessage(t MsgType) Message {
	switch t {
	case MsgHello:
		return &Hello{}
	case MsgAuthRequest:
		return &AuthRequest{}
	case MsgAuthResponse:
		return &AuthResponse{}
	case MsgSessionConfig:
		return &SessionConfig{}
	case MsgSessionReady:
		return &SessionReady{}
	case MsgPLI:
		return &PLI{}
	case MsgRefInvalidate:
		return &RefInvalidate{}
	case MsgStatsReport:
		return &StatsReport{}
	case MsgGoodbye:
		return &Goodbye{}
	case MsgCapabilities:
		return &Capabilities{}
	case MsgProfile:
		return &Profile{}
	case MsgResize:
		return &Resize{}
	case MsgPeerState:
		return &PeerState{}
	case MsgHostStats:
		return &HostStats{}
	case MsgCursorState:
		return &CursorState{}
	case MsgStream:
		return &Stream{}
	case MsgCursorShape:
		return &CursorShape{}
	case MsgSwitchDisplay:
		return &SwitchDisplay{}
	case MsgDisplayPhase:
		return &DisplayPhase{}
	case MsgProbeRequest:
		return &ProbeRequest{}
	case MsgProbeDone:
		return &ProbeDone{}
	case MsgInputState:
		return &InputState{}
	case MsgFileOffer:
		return &FileOffer{}
	case MsgFileDecision:
		return &FileDecision{}
	case MsgFileProgress:
		return &FileProgress{}
	case MsgFileCancel:
		return &FileCancel{}
	case MsgInputTrace:
		return &InputTrace{}
	}
	return nil
}

func boolByte(v bool) byte {
	if v {
		return 1
	}
	return 0
}

func appendString(b []byte, s string) []byte {
	if len(s) > maxString {
		s = s[:maxString]
	}
	b = binary.BigEndian.AppendUint16(b, uint16(len(s)))
	return append(b, s...)
}

type decoder struct {
	b        []byte
	bad      bool
	tooLarge bool
}

func (d *decoder) take(n int) []byte {
	if d.bad || len(d.b) < n {
		d.bad = true
		return nil
	}
	v := d.b[:n]
	d.b = d.b[n:]
	return v
}

func (d *decoder) u8() uint8 {
	if v := d.take(1); v != nil {
		return v[0]
	}
	return 0
}

func (d *decoder) boolean() bool {
	switch d.u8() {
	case 0:
		return false
	case 1:
		return true
	}
	d.bad = true
	return false
}

func (d *decoder) u16() uint16 {
	if v := d.take(2); v != nil {
		return binary.BigEndian.Uint16(v)
	}
	return 0
}

func (d *decoder) u32() uint32 {
	if v := d.take(4); v != nil {
		return binary.BigEndian.Uint32(v)
	}
	return 0
}

func (d *decoder) u64() uint64 {
	if v := d.take(8); v != nil {
		return binary.BigEndian.Uint64(v)
	}
	return 0
}

func (d *decoder) bytes(dst []byte) {
	if v := d.take(len(dst)); v != nil {
		copy(dst, v)
	}
}

func (d *decoder) str() string {
	n := int(d.u16())
	if n > maxString {
		d.bad = true
		return ""
	}
	return string(d.take(n))
}

// json reads a u32-length JSON blob into a fresh slice (nil when empty).
func (d *decoder) json() []byte {
	n := d.u32()
	if n > MaxCapsJSON {
		d.bad, d.tooLarge = true, true
		return nil
	}
	return append([]byte(nil), d.take(int(n))...)
}

// FeatureInputSync advertises reliable input barriers alongside input datagrams.
const FeatureInputSync uint32 = 1 << 19
const MsgInputState MsgType = 25

// InputState supersedes key and mouse edges through Seq. Detached marks
// gamepad slots to neutralize, not slots whose state is otherwise unchanged.
type InputState struct {
	Seq      uint32
	Keys     []uint16
	Buttons  uint8
	Detached uint16
}

func (*InputState) Type() MsgType { return MsgInputState }

func (m *InputState) appendBody(b []byte) []byte {
	b = binary.BigEndian.AppendUint32(b, m.Seq)
	b = append(b, m.Buttons)
	b = binary.BigEndian.AppendUint16(b, m.Detached)
	b = append(b, byte(len(m.Keys)))
	for _, u := range m.Keys {
		b = binary.BigEndian.AppendUint16(b, u)
	}
	return b
}

func (m *InputState) decodeBody(d *decoder) {
	m.Seq = d.u32()
	m.Buttons = d.u8()
	m.Detached = d.u16()
	n := int(d.u8())
	if m.Buttons & ^uint8(0x3e) != 0 || len(d.b) != 2*n {
		d.bad = true
		return
	}
	var seen [256]bool
	for range n {
		u := d.u16()
		if u == 0 || u > 255 || seen[u] {
			d.bad = true
			return
		}
		seen[u] = true
		m.Keys = append(m.Keys, u)
	}
}
