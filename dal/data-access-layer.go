package dal

// We are starting by building the Data Access Layer
// This layer handles all the disk operations (Reading & Writing), responsible for organizing the data on disk
// It is the only layer that is aware of the disk structure (in this case, we are using B-Trees)

import (
	"errors"
	"fmt"
	"os"
)

type pgNum uint32

type page struct {
	Num  pgNum
	Data []byte
}

type Options struct {
	PageSize       int
	MinFillPercent float32
	MaxFillPercent float32
}

var DefaulOptions = &Options{
	MinFillPercent: 0.5,
	MaxFillPercent: 0.5,
}

type DataLayer struct {
	file           *os.File
	pageSize       int
	minFillPercent float32
	maxFillPercent float32

	*Freelist
	*Meta
	freelistPage pgNum
}

func NewDataLayer(path string, options *Options) (*DataLayer, error) {
	dal := &DataLayer{
		Meta:           NewEmptyMeta(),
		pageSize:       options.PageSize,
		minFillPercent: options.MinFillPercent,
		maxFillPercent: options.MaxFillPercent,
		// Freelist:       NewFreelist(),
		// pageSize: os.Getpagesize(),
	}

	if _, err := os.Stat(path); err == nil {
		dal.file, err = os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0666)
		if err != nil {
			_ = dal.Close()
			return nil, err
		}

		meta, err := dal.ReadMeta()
		if err != nil {
			return nil, err
		}
		dal.Meta = meta

		freelist, err := dal.ReadFreelist()
		if err != nil {
			return nil, err
		}
		dal.Freelist = freelist
	} else if errors.Is(err, os.ErrNotExist) {
		dal.file, err = os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0666)
		if err != nil {
			_ = dal.Close()
			return nil, err
		}

		dal.Freelist = NewFreelist()
		dal.freelistPage = dal.GetNextPage()
		_, err := dal.WriteFreelist()
		if err != nil {
			return nil, err
		}
		_, err = dal.WriteMeta(dal.Meta)
		if err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	return dal, nil
}

// The operations:

// 1. Allocate an empty page
func (dal *DataLayer) AllocateEmptyPage() *page {
	return &page{
		Data: make([]byte, dal.pageSize),
	}
}

// 2. Writes a page to disk
func (dal *DataLayer) WritePageToDisk(page *page) error {
	offset := int64(page.Num) * int64(dal.pageSize)
	_, err := dal.file.WriteAt(page.Data, offset)

	if err != nil {
		return fmt.Errorf("failed to write page: %s", err)
	}
	return nil
}

// 3. Reads Page from a disk
func (dal *DataLayer) ReadPageFromDisk(pageNum pgNum) (*page, error) {
	p := dal.AllocateEmptyPage()

	offset := int64(pageNum) * int64(dal.pageSize)

	_, err := dal.file.ReadAt(p.Data, int64(offset))

	if err != nil {
		return nil, err
	}
	return p, nil
}

// 4. Closes the file
func (dal *DataLayer) Close() error {
	if dal.file != nil {
		err := dal.file.Close()
		if err != nil {
			return fmt.Errorf("failed to close file: %s", err)
		}
		dal.file = nil
	}
	return nil

}

// 5. Write Metadata
func (dal *DataLayer) WriteMeta(meta *Meta) (*page, error) {
	p := dal.AllocateEmptyPage()

	p.Num = metaPageNum
	meta.SerializeMeta(p.Data)

	err := dal.WritePageToDisk(p)
	if err != nil {
		return nil, err
	}
	return p, nil
}

// 6. Read Metadata
func (dal *DataLayer) ReadMeta() (*Meta, error) {
	p, err := dal.ReadPageFromDisk(metaPageNum)
	if err != nil {
		return nil, err
	}
	meta := NewEmptyMeta()
	meta.DeserializeMeta(p.Data)

	return meta, nil
}

// 7. Write Freelist
func (dal *DataLayer) WriteFreelist() (*page, error) {
	p := dal.AllocateEmptyPage()
	p.Num = dal.freelistPage
	dal.Freelist.SerializeFreelist(p.Data)

	err := dal.WritePageToDisk(p)
	if err != nil {
		return nil, err
	}
	dal.freelistPage = p.Num
	return p, nil
}

// 8. Read Freelist
func (dal *DataLayer) ReadFreelist() (*Freelist, error) {
	p, err := dal.ReadPageFromDisk(dal.freelistPage)
	if err != nil {
		return nil, err
	}
	freelist := NewFreelist()
	freelist.DeserializeFreelist(p.Data)
	return freelist, nil
}

// 9. Write Node
func (dal *DataLayer) WriteNode(node *Node) (*Node, error) {
	p := dal.AllocateEmptyPage()
	if node.PageNum == 0 {
		p.Num = dal.GetNextPage()
		node.PageNum = p.Num
	} else {
		p.Num = node.PageNum
	}

	p.Data = node.SerializeNode(p.Data)

	err := dal.WritePageToDisk(p)
	if err != nil {
		return nil, err
	}
	return node, nil
}

// 10. Get Node:
func (dal *DataLayer) GetNode(pageNum pgNum) (*Node, error) {
	p, err := dal.ReadPageFromDisk(pageNum)
	if err != nil {
		return nil, err
	}

	node := NewEmptyNode()
	node.DeserializeNode(p.Data)
	node.PageNum = pageNum
	node.DataLayer = dal

	return node, nil
}

// 11. Delete Node:
func (dal *DataLayer) DeleteNode(pageNum pgNum) {
	dal.Freelist.FreePage(pageNum)
}

func (dal *DataLayer) MaxThreshold() float32 {
	return float32(dal.pageSize) * dal.maxFillPercent
}

func (dal *DataLayer) isOverPopulated(node *Node) bool {
	return float32(node.NodeSize()) > dal.MaxThreshold()
}

func (dal *DataLayer) MinThreshold() float32 {
	return float32(dal.pageSize) * dal.minFillPercent
}

func (dal *DataLayer) isUnderPopulated(node *Node) bool {
	return float32(node.NodeSize()) < dal.MinThreshold()
}

// getting the split index:
func (dal *DataLayer) GetSplitIndex(node *Node) int {
	size := nodeHeaderSize

	for i := range node.Items {
		size += node.ElementSize(i)

		if float32(size) > dal.MaxThreshold() && i < len(node.Items)-1 {
			return i
		}
	}

	return -1
}

func (dal *DataLayer) NewNode(items []Item, childNodes []pgNum) *Node {
	return &Node{
		DataLayer:  dal,
		PageNum:    dal.GetNextPage(),
		Items:      items,
		childNodes: childNodes,
	}
}
