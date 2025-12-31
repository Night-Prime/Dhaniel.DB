package dal

import (
	"encoding/binary"
)

// Here, we keep track of the maximum number of pages and free pages

// type pgNum uint32
var initalPage uint32

type Freelist struct {
	MaxPage   pgNum
	FreePages []pgNum
}

func NewFreelist() *Freelist {
	return &Freelist{
		MaxPage:   pgNum(initalPage),
		FreePages: []pgNum{},
	}
}

func (f *Freelist) GetNextPage() pgNum {
	if len(f.FreePages) != 0 {
		pageID := f.FreePages[len(f.FreePages)-1]
		f.FreePages = f.FreePages[:len(f.FreePages)-1]
		return pageID
	}

	f.MaxPage += 1
	return f.MaxPage
}

func (f *Freelist) FreePage(page pgNum) {
	f.FreePages = append(f.FreePages, page)
}

func (f *Freelist) SerializeFreelist(buf []byte) []byte {
	pos := 0

	binary.LittleEndian.PutUint32(buf[pos:], uint32(f.MaxPage))
	pos += 4

	binary.LittleEndian.PutUint16(buf[pos:], uint16(len(f.FreePages)))
	pos += 2

	for _, page := range f.FreePages {
		binary.LittleEndian.PutUint64(buf[pos:], uint64(page))
		pos += pageNumSize
	}

	return buf
}

func (f *Freelist) DeserializeFreelist(buf []byte) {
	pos := 0
	f.MaxPage = pgNum(binary.LittleEndian.Uint32(buf[pos:]))
	pos += 4

	releasedPageCount := int(binary.LittleEndian.Uint16(buf[pos:]))
	pos += 2

	for i := 0; i < releasedPageCount; i++ {
		f.FreePages = append(f.FreePages, pgNum(binary.LittleEndian.Uint64(buf[pos:])))
		pos += pageNumSize
	}
}
