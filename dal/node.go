package dal

import (
	"bytes"
	"encoding/binary"
)

// This handles the index (B-Tree) operations of the DB

type Item struct {
	Key   []byte
	Value []byte
}

type Node struct {
	*DataLayer
	tx *tx

	PageNum    pgNum
	Items      []Item
	childNodes []pgNum
}

func NewEmptyNode() *Node {
	return &Node{}
}

func newItem(key []byte, val []byte) Item {
	return Item{
		Key:   key,
		Value: val,
	}
}

func (n *Node) isLeaf() bool {
	return len(n.childNodes) == 0
}

func (n *Node) ElementSize(i int) int {
	size := 0
	size += len(n.Items[i].Key)
	size += len(n.Items[i].Value)
	size += pageNumSize

	return size
}

func (n *Node) NodeSize() int {
	size := 0
	size += nodeHeaderSize

	for i := range n.Items {
		size += n.ElementSize(i)
	}

	size += pageNumSize
	return size
}

func (n *Node) SerializeNode(buf []byte) []byte {
	leftPos := 0
	rightPos := len(buf) - 1

	isLeaf := n.isLeaf()
	var bitSetVar uint64

	if isLeaf {
		bitSetVar = 1
	}

	buf[leftPos] = byte(bitSetVar)
	leftPos += 1

	binary.LittleEndian.PutUint16(buf[leftPos:], uint16(len(n.Items)))
	leftPos += 2

	for i := 0; i < len(n.Items); i++ {
		item := n.Items[i]

		// when it is not a leaf node, we need to store the child node
		if !isLeaf {
			childNode := n.childNodes[i]
			binary.LittleEndian.PutUint64((buf[leftPos:]), uint64(childNode))
			leftPos += pageNumSize
		}

		// the key & value length:
		klen := len(item.Key)
		vlen := len(item.Value)

		// then i find offset:
		offset := rightPos - klen - vlen - 4
		binary.LittleEndian.PutUint16(buf[leftPos:], uint16(offset))
		leftPos += 2

		rightPos -= vlen
		copy(buf[rightPos:], item.Value)
		rightPos -= 2
		buf[rightPos] = byte(vlen)

		rightPos -= klen
		copy(buf[rightPos:], item.Key)
		rightPos -= 2
		buf[rightPos] = byte(klen)

	}

	if !isLeaf {
		// we therefore write to the last node:
		lastChildNode := n.childNodes[len(n.childNodes)-1]
		// Write the child page as a fixed size of 8 bytes
		binary.LittleEndian.PutUint64(buf[leftPos:], uint64(lastChildNode))
	}

	return buf
}

func (n *Node) DeserializeNode(buf []byte) {
	leftPos := 0

	isLeaf := uint16(buf[0])

	itemsCount := binary.LittleEndian.Uint16(buf[1:3])
	leftPos += 3

	for i := 0; i < int(itemsCount); i++ {
		if isLeaf == 0 {
			pageNum := binary.LittleEndian.Uint64(buf[leftPos:])
			leftPos += pageNumSize

			n.childNodes = append(n.childNodes, pgNum(pageNum))
		}

		offset := binary.LittleEndian.Uint16(buf[leftPos:])
		leftPos += 2

		klen := uint16(buf[int(offset)])
		offset += 2

		key := buf[offset : offset+klen]
		offset += klen

		vlen := uint16(buf[int(offset)])
		offset += 2

		value := buf[offset : offset+vlen]
		offset += vlen

		n.Items = append(n.Items, newItem(key, value))
	}

	if isLeaf == 0 {
		pageNum := pgNum(binary.LittleEndian.Uint64(buf[leftPos:]))
		n.childNodes = append(n.childNodes, pageNum)
	}
}

func (n *Node) WriteNode(node *Node) (*Node, error) {
	return n.tx.WriteNode(node)
}

func (n *Node) WriteNodes(nodes ...*Node) error {
	for _, node := range nodes {
		_, err := n.WriteNode(node)
		if err != nil {
			return err
		}
	}
	return nil
}

func (n *Node) GetNode(pageNum pgNum) (*Node, error) {
	return n.tx.GetNode(pageNum)
}

// Tree search operations:
func (n *Node) FindKeyinNode(key []byte) (bool, int) {
	for i, existingItem := range n.Items {
		res := bytes.Compare(existingItem.Key, key)
		if res == 0 {
			return true, i
		}

		if res == 1 {
			return false, i
		}
	}
	return false, len(n.Items)
}

func (n *Node) FindKey(key []byte, isLeaf bool) (int, *Node, []*Node, []int, error) {
	ancestors := []*Node{}
	accumilatedIndexes := []int{}
	index, node, ancestors, accumilatedIndexes, err := n.FindKeyHelper(n, key, ancestors, accumilatedIndexes)
	if err != nil {
		return -1, nil, nil, nil, err
	}

	return index, node, ancestors, accumilatedIndexes, nil

}

// this is recursive and searches for the key in the tree
func (n *Node) FindKeyHelper(node *Node, key []byte, ancestors []*Node, indexes []int) (int, *Node, []*Node, []int, error) {
	// checks the current node for the key
	wasFound, index := node.FindKeyinNode(key)
	// if found, return the index and node
	if wasFound {
		return index, node, ancestors, indexes, nil
	}

	// if not found, check if the node is a leaf
	if node.isLeaf() {
		return -1, node, ancestors, indexes, nil
	}

	ancestors = append(ancestors, node)
	indexes = append(indexes, index)

	// if not found, go deeper & get the next child node
	nextChild, err := node.GetNode(node.childNodes[index])
	if err != nil {
		return -1, nil, nil, nil, err
	}
	// would keep calling itself until it finds the key
	return n.FindKeyHelper(nextChild, key, ancestors, indexes)
}

// algorithm for insertion:

func (n *Node) addItem(item *Item, insertionIndex int) int {
	if len(n.Items) == insertionIndex {
		n.Items = append(n.Items, *item)
		return insertionIndex
	}

	n.Items = append(n.Items[:insertionIndex+1], n.Items[insertionIndex:]...)
	n.Items[insertionIndex] = *item
	return insertionIndex
}

// check if node size is bigger than the size of the page
func (n *Node) isOverPopulated() bool {
	return n.tx.db.isOverPopulated(n)
}

// check if node size is smaller than the size of the page
func (n *Node) isUnderPopulated() bool {
	return n.tx.db.isUnderPopulated(n)
}

// split the node:

func (n *Node) splitNode(nodeToSplit *Node, nodeToSplitIndex int) {
	splitIndex := nodeToSplit.tx.db.GetSplitIndex(nodeToSplit)

	middleItem := nodeToSplit.Items[splitIndex]
	var newNode *Node

	if nodeToSplit.isLeaf() {
		newNode = n.tx.NewNode(nodeToSplit.Items[splitIndex+1:], nil)
		nodeToSplit.Items = nodeToSplit.Items[:splitIndex]
	} else {
		newNode = n.tx.NewNode(nodeToSplit.Items[splitIndex+1:], nodeToSplit.childNodes[splitIndex+1:])
		nodeToSplit.Items = nodeToSplit.Items[:splitIndex]
		nodeToSplit.childNodes = nodeToSplit.childNodes[:splitIndex+1]
	}

	n.addItem(&middleItem, nodeToSplitIndex)

	if len(n.childNodes) == nodeToSplitIndex+1 {
		n.childNodes = append(n.childNodes, newNode.PageNum)
	} else {
		n.childNodes = append(n.childNodes[:nodeToSplitIndex+1], n.childNodes[nodeToSplitIndex:]...)
		n.childNodes[nodeToSplitIndex+1] = newNode.PageNum
	}

	n.WriteNodes(n, nodeToSplit, newNode)
}

func (n *Node) RemoveItemFromLeaf(index int) {
	n.Items = append(n.Items[:index], n.Items[index+1:]...)
	n.WriteNode(n)
}

func (n *Node) RemoveItemFromInternal(index int) ([]*Node, []int, error) {
	affectedNodes := make([]*Node, 0)
	affectedIndexes := make([]int, 0)

	aNode, err := n.GetNode(n.childNodes[index])
	if err != nil {
		return nil, nil, err
	}

	for !aNode.isLeaf() {
		affectedNodes = append(affectedNodes, aNode)

		traversingIndex := len(aNode.childNodes) - 1
		aNode, err = n.GetNode(aNode.childNodes[traversingIndex])
		if err != nil {
			return nil, nil, err
		}
		affectedIndexes = append(affectedIndexes, traversingIndex)
	}
	affectedNodes = append(affectedNodes, aNode)

	n.Items[index] = aNode.Items[len(aNode.Items)-1]
	aNode.Items = aNode.Items[:len(aNode.Items)-1]
	n.WriteNodes(n, aNode)

	return affectedNodes, affectedIndexes, nil
}

func RotateRight(aNode, pNode, bNode *Node, bNodeIndex int) {
	aNodeItem := aNode.Items[len(aNode.Items)-1]
	aNode.Items = aNode.Items[:len(aNode.Items)-1]

	pNodeItemIndex := bNodeIndex
	if isFirst(bNodeIndex) {
		pNodeItemIndex = 0
	}

	pNodeItem := pNode.Items[pNodeItemIndex]
	pNode.Items[pNodeItemIndex] = aNodeItem

	bNode.Items = append([]Item{pNodeItem}, bNode.Items...)

	if !aNode.isLeaf() {
		childNodeToShift := aNode.childNodes[len(aNode.childNodes)-1]
		aNode.childNodes = aNode.childNodes[:len(aNode.childNodes)-1]
		bNode.childNodes = append([]pgNum{childNodeToShift}, bNode.childNodes...)
	}

}

func RotateLeft(aNode, pNode, bNode *Node, bNodeIndex int) {
	bNodeItem := bNode.Items[0]
	bNode.Items = bNode.Items[1:]

	pNodeItemIndex := bNodeIndex

	if isLast(bNodeIndex, pNode) {
		pNodeItemIndex = len(pNode.Items) - 1
	}

	pNodeItem := pNode.Items[pNodeItemIndex]
	pNode.Items[pNodeItemIndex] = bNodeItem

	aNode.Items = append(aNode.Items, pNodeItem)

	if !bNode.isLeaf() {
		childNodeToShift := bNode.childNodes[0]
		bNode.childNodes = bNode.childNodes[1:]
		aNode.childNodes = append(aNode.childNodes, childNodeToShift)
	}

}

func (n *Node) Merge(bNode *Node, bNodeIndex int) error {
	aNode, err := n.GetNode(n.childNodes[bNodeIndex-1])
	if err != nil {
		return err
	}

	pNodeItem := n.Items[bNodeIndex-1]
	n.Items = append(n.Items[:bNodeIndex-1], n.Items[bNodeIndex:]...)
	aNode.Items = append(aNode.Items, pNodeItem)

	if !aNode.isLeaf() {
		aNode.childNodes = append(aNode.childNodes, bNode.childNodes...)
	}

	n.WriteNodes(aNode, n)
	n.tx.db.DeleteNode(bNode.PageNum)

	return nil
}

func (n *Node) RebalanceRemove(unbalancedNode *Node, unbalancedNodeIndex int) error {
	pNode := n

	// rotatting to the right:
	if unbalancedNodeIndex != 0 {
		leftNode, err := n.GetNode(pNode.childNodes[unbalancedNodeIndex+1])
		if err != nil {
			return err
		}

		if leftNode.canSpareAnElement() {
			RotateRight(leftNode, pNode, unbalancedNode, unbalancedNodeIndex)
			n.WriteNodes(leftNode, pNode, unbalancedNode)
			return nil
		}
	}

	// rotating to the Left:
	if unbalancedNodeIndex != len(pNode.childNodes)-1 {
		rightNode, err := n.GetNode(pNode.childNodes[unbalancedNodeIndex+1])
		if err != nil {
			return err
		}

		if rightNode.canSpareAnElement() {
			RotateLeft(unbalancedNode, pNode, rightNode, unbalancedNodeIndex)
			n.WriteNodes(unbalancedNode, pNode, rightNode)
			return nil
		}
	}

	if unbalancedNodeIndex == 0 {
		rightNode, err := n.GetNode(n.childNodes[unbalancedNodeIndex+1])
		if err != nil {
			return err
		}

		return pNode.Merge(rightNode, unbalancedNodeIndex+1)
	}

	return pNode.Merge(unbalancedNode, unbalancedNodeIndex)
}

func isFirst(index int) bool {
	return index == 0
}

func isLast(index int, parent *Node) bool {
	return index == len(parent.childNodes)-1
}

func (n *Node) canSpareAnElement() bool {
	if len(n.Items) == 0 {
		return false
	}
	return float32(n.NodeSize()-n.ElementSize(0)) > n.DataLayer.MinThreshold()
}
