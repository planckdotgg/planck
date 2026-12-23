package wire

import "encoding/binary"

const (
	MsgFileOffer MsgType = 26 + iota
	MsgFileDecision
	MsgFileProgress
	MsgFileCancel
)
const (
	StreamFileTransfer byte   = 2
	MaxFiles                  = 500
	MaxFileBytes       uint64 = 2 << 30
	MaxBatchBytes      uint64 = 4 << 30
	MaxFilePath               = maxString
)

type FileHeader struct {
	TransferID   uint64
	FileIndex    uint32
	DeclaredSize uint64
}

type FileOfferEntry struct {
	Path string
	Size uint64
}

type FileOffer struct {
	TransferID uint64
	Files      []FileOfferEntry
	TotalBytes uint64
}

type FileDecision struct {
	TransferID          uint64
	Accepted            bool
	Destination, Reason string
}

type FileProgress struct {
	TransferID, BytesReceived uint64
	FilesCompleted            uint32
	Done                      bool
	Error                     string
}

type FileCancel struct {
	TransferID uint64
	Reason     string
}

func (*FileOffer) Type() MsgType    { return MsgFileOffer }
func (*FileDecision) Type() MsgType { return MsgFileDecision }
func (*FileProgress) Type() MsgType { return MsgFileProgress }
func (*FileCancel) Type() MsgType   { return MsgFileCancel }

func (m *FileOffer) bodyTooLarge() bool {
	if len(m.Files) > MaxFiles {
		return true
	}
	n := 4 + 1 + 8 + 8 + 2
	for _, f := range m.Files {
		if len(f.Path) > MaxFilePath {
			return true
		}
		n += 10 + len(f.Path)
	}
	return n >= MaxControlLen
}

func (m *FileOffer) appendBody(b []byte) []byte {
	b = binary.BigEndian.AppendUint64(b, m.TransferID)
	b = binary.BigEndian.AppendUint64(b, m.TotalBytes)
	b = binary.BigEndian.AppendUint16(b, uint16(len(m.Files)))
	for _, f := range m.Files {
		b = binary.BigEndian.AppendUint64(appendString(b, f.Path), f.Size)
	}
	return b
}

func (m *FileOffer) decodeBody(d *decoder) {
	m.TransferID, m.TotalBytes = d.u64(), d.u64()
	n := d.u16()
	if n > MaxFiles || len(d.b)+23 >= MaxControlLen {
		d.tooLarge = true
		return
	}
	m.Files = make([]FileOfferEntry, n)
	for i := range m.Files {
		m.Files[i] = FileOfferEntry{d.str(), d.u64()}
	}
}

func (m *FileDecision) appendBody(b []byte) []byte {
	b = binary.BigEndian.AppendUint64(b, m.TransferID)
	return appendString(appendString(append(b, boolByte(m.Accepted)), m.Destination), m.Reason)
}

func (m *FileDecision) decodeBody(d *decoder) {
	m.TransferID, m.Accepted, m.Destination, m.Reason = d.u64(), d.boolean(), d.str(), d.str()
}

func (m *FileProgress) appendBody(b []byte) []byte {
	b = binary.BigEndian.AppendUint64(b, m.TransferID)
	b = binary.BigEndian.AppendUint64(b, m.BytesReceived)
	b = binary.BigEndian.AppendUint32(b, m.FilesCompleted)
	return appendString(append(b, boolByte(m.Done)), m.Error)
}

func (m *FileProgress) decodeBody(d *decoder) {
	m.TransferID, m.BytesReceived, m.FilesCompleted, m.Done, m.Error = d.u64(), d.u64(), d.u32(), d.boolean(), d.str()
}

func (m *FileCancel) appendBody(b []byte) []byte {
	return appendString(binary.BigEndian.AppendUint64(b, m.TransferID), m.Reason)
}

func (m *FileCancel) decodeBody(d *decoder) { m.TransferID, m.Reason = d.u64(), d.str() }
