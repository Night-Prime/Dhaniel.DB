package dal

import (
	"bytes"
	"encoding/binary"
)

type Collection struct {
	name []byte
	root pgNum
	tx   *tx

	dal *DataLayer
}

// Serialize converts the collection to bytes for storage
// Format: [name_length (2 bytes)][name (variable)][root (8 bytes)]
func (c *Collection) Serialize() []byte {
	buf := make([]byte, 2+len(c.name)+pageNumSize)
	pos := 0

	// Write name length and name
	binary.LittleEndian.PutUint16(buf[pos:], uint16(len(c.name)))
	pos += 2

	copy(buf[pos:], c.name)
	pos += len(c.name)

	// Write root page number
	binary.LittleEndian.PutUint64(buf[pos:], uint64(c.root))

	return buf
}

// Deserialize populates the collection from an Item's value
func (c *Collection) Deserialize(item *Item) {
	buf := item.Value
	pos := 0

	// Read name length and name
	nameLen := binary.LittleEndian.Uint16(buf[pos:])
	pos += 2

	c.name = make([]byte, nameLen)
	copy(c.name, buf[pos:pos+int(nameLen)])
	pos += int(nameLen)

	// Read root page number
	c.root = pgNum(binary.LittleEndian.Uint64(buf[pos:]))
}

func (dal *DataLayer) NewCollection(name []byte, root pgNum) *Collection {
	return &Collection{
		name: name,
		root: root,
		dal:  dal,
	}
}

func NewEmptyCollection() *Collection {
	return &Collection{
		name: nil,
		root: 0,
		dal:  nil,
	}
}

func (c *Collection) Find(key []byte) (*Item, error) {
	if !c.tx.isWrite {
		return nil, writeInsideReadTxErr
	}
	n, err := c.tx.GetNode(c.root)
	if err != nil {
		return nil, err
	}

	index, containingNode, _, _, err := n.FindKey(key, true)
	if err != nil {
		return nil, err
	}

	if index == -1 {
		return nil, nil
	}

	return &containingNode.Items[index], nil
}

func (c *Collection) Put(key []byte, value []byte) error {
	if !c.tx.isWrite {
		return writeInsideReadTxErr
	}
	i := newItem(key, value)

	var root *Node
	var err error
	if c.root == 0 {
		root, err = c.tx.WriteNode(c.tx.NewNode([]Item{i}, []pgNum{}))
		if err != nil {
			return err
		}
		c.root = root.PageNum
		return nil
	} else {
		root, err = c.tx.GetNode(c.root)
		if err != nil {
			return err
		}
	}

	insertionIndex, nodeToInsertIn, ancestors, ancestorsIndexes, err := root.FindKey(i.Key, false)
	if err != nil {
		return err
	}

	// If we found an exact match, just update the value
	if nodeToInsertIn.Items != nil && insertionIndex != -1 && bytes.Equal(nodeToInsertIn.Items[insertionIndex].Key, i.Key) {
		nodeToInsertIn.Items[insertionIndex] = i
	} else {
		// Otherwise, add the item. Note: FindKey returns -1 if not found, but we need the insertion point.
		// nodeToInsertIn returned by FindKey helper (when not found) IS the leaf node where it should go.
		// But we need the correct position. FindKeyinNode gives us the position index even if not found.
		_, pos := nodeToInsertIn.FindKeyinNode(i.Key)
		nodeToInsertIn.addItem(&i, pos)
	}

	_, err = nodeToInsertIn.WriteNode(nodeToInsertIn)
	if err != nil {
		return err
	}

	// Check for splits upwards
	for i := len(ancestors) - 1; i >= 0; i-- {
		pnode := ancestors[i]
		nodeIndex := ancestorsIndexes[i]

		childNode := nodeToInsertIn
		if i == len(ancestors)-1 {
			// First iteration: child is nodeToInsertIn, parent is ancestors[i]
		} else {
			// Subsequent iterations: child was the old parent
			childNode = ancestors[i+1]
		}

		if childNode.isOverPopulated() {
			pnode.splitNode(childNode, nodeIndex)
		}

		// Move up
		nodeToInsertIn = pnode // prepare for next iteration comparison or just correctness
	}

	// Handle root
	rootNode := root
	if len(ancestors) > 0 {
		rootNode = ancestors[0]
	}
	// If the ancestors list was empty, it means we inserted into root directly (it was a leaf)

	if rootNode.isOverPopulated() {
		newRoot := c.tx.NewNode([]Item{}, []pgNum{rootNode.PageNum})
		newRoot.splitNode(rootNode, 0)

		// commit newly created root
		newRoot, err = c.tx.WriteNode(newRoot)
		if err != nil {
			return err
		}

		c.root = newRoot.PageNum
	}

	return nil
}

func (c *Collection) Remove(key []byte) error {
	if !c.tx.isWrite {
		return writeInsideReadTxErr
	}
	// first, we find the root node:
	rootNode, err := c.tx.GetNode(c.root)
	if err != nil {
		return err
	}

	removeItemIndex, nodeToRemoveFrom, ancestors, indexes, err := rootNode.FindKey(key, true)
	if err != nil {
		return err
	}

	if removeItemIndex == -1 {
		return nil
	}

	if nodeToRemoveFrom.isLeaf() {
		nodeToRemoveFrom.RemoveItemFromLeaf(removeItemIndex)
		ancestors = append(ancestors, nodeToRemoveFrom)
	} else {
		affectedNodes, affectedIndexes, err := nodeToRemoveFrom.RemoveItemFromInternal(removeItemIndex)
		if err != nil {
			return err
		}

		ancestors = append(ancestors, nodeToRemoveFrom)
		indexes = append(indexes, removeItemIndex)

		ancestors = append(ancestors, affectedNodes...)
		indexes = append(indexes, affectedIndexes...)
	}

	for i := len(ancestors) - 2; i >= 0; i-- {
		pnode := ancestors[i]
		node := ancestors[i+1]
		if node.isUnderPopulated() {
			err = pnode.RebalanceRemove(node, indexes[i])
			if err != nil {
				return err
			}
		}
	}

	rootNode = ancestors[0]
	if len(rootNode.Items) == 0 && len(rootNode.childNodes) > 0 {
		c.root = ancestors[1].PageNum
	}

	return nil
}
