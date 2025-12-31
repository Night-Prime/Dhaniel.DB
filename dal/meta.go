package dal

import (
	"encoding/binary"
)

// Metadata is stored on the first page of the file

const (
	magicNumber uint32 = 0xD00DB00D
	metaPageNum        = 0
)

type Meta struct {
	Root         pgNum
	freelistPage pgNum
}

func NewEmptyMeta() *Meta {
	return &Meta{}
}

func (m *Meta) SerializeMeta(buf []byte) {
	pos := 0

	binary.LittleEndian.PutUint32(buf[pos:], magicNumber)
	pos += MagicNumberSize

	binary.LittleEndian.PutUint64(buf[pos:], uint64(m.Root))
	pos += pageNumSize

	binary.LittleEndian.PutUint64(buf[pos:], uint64(m.freelistPage))
	pos += pageNumSize

}

func (m *Meta) DeserializeMeta(buf []byte) {
	pos := 0

	magicNumberRes := binary.LittleEndian.Uint32(buf[pos:])
	pos += MagicNumberSize

	if magicNumberRes != magicNumber {
		panic("The file is not a libra db file")
	}

	m.Root = pgNum(binary.LittleEndian.Uint64(buf[pos:]))
	pos += pageNumSize

	m.freelistPage = pgNum(binary.LittleEndian.Uint64(buf[pos:]))
	pos += pageNumSize

}
