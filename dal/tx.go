package dal

type tx struct {
	dirtyNodes     map[pgNum]*Node
	pagesToDelete  []pgNum
	allocatedPages []pgNum
	db             *DB
	isWrite        bool
}

func newTx(db *DB, isWrite bool) *tx {
	return &tx{
		dirtyNodes:     map[pgNum]*Node{},
		pagesToDelete:  make([]pgNum, 0),
		allocatedPages: make([]pgNum, 0),
		isWrite:        isWrite,
		db:             db,
	}
}

func (tx *tx) Rollback() {
	if !tx.isWrite {
		tx.db.rwLock.RUnlock()
		return
	}

	tx.dirtyNodes = nil
	tx.pagesToDelete = nil

	for _, pageNum := range tx.allocatedPages {
		tx.db.Freelist.FreePage(pageNum)
	}
	tx.allocatedPages = nil
	tx.db.rwLock.Unlock()
}

// Transaction-aware node operations that delegate to the database layer

func (tx *tx) GetNode(pageNum pgNum) (*Node, error) {
	node, err := tx.db.GetNode(pageNum)
	if err != nil {
		return nil, err
	}
	node.tx = tx
	return node, nil
}

func (tx *tx) WriteNode(node *Node) (*Node, error) {
	node.tx = tx
	return tx.db.WriteNode(node)
}

func (tx *tx) NewNode(items []Item, childNodes []pgNum) *Node {
	node := tx.db.NewNode(items, childNodes)
	node.tx = tx
	return node
}

func (tx *tx) GetCollection(name []byte) (*Collection, error) {
	rootCollection := tx.GetRootCollection()
	item, err := rootCollection.Find(name)
	if err != nil {
		return nil, err
	}

	if item == nil {
		return nil, nil
	}

	collection := NewEmptyCollection()
	collection.Deserialize(item)
	collection.tx = tx
	return collection, nil
}

func (tx *tx) Commit() error {
	if !tx.isWrite {
		return nil
	}

	for _, node := range tx.dirtyNodes {
		_, err := tx.db.WriteNode(node)
		if err != nil {
			return err
		}
	}

	for _, pageNum := range tx.pagesToDelete {
		tx.db.DeleteNode(pageNum)
	}

	_, err := tx.db.WriteFreelist()
	if err != nil {
		return err
	}

	tx.dirtyNodes = nil
	tx.pagesToDelete = nil
	tx.allocatedPages = nil
	tx.db.rwLock.Unlock()
	return nil
}

// get root collection:

func (tx *tx) GetRootCollection() *Collection {
	rootCollection := NewEmptyCollection()
	rootCollection.root = tx.db.Root
	rootCollection.tx = tx
	return rootCollection
}

func (tx *tx) CreateCollection(name []byte) (*Collection, error) {
	if !tx.isWrite {
		return nil, writeInsideReadTxErr
	}

	newCollectionPage, err := tx.db.WriteNode(NewEmptyNode())
	if err != nil {
		return nil, err
	}

	newCollection := NewEmptyCollection()
	newCollection.name = name
	newCollection.root = newCollectionPage.PageNum
	return tx.createCollection(newCollection)
}

func (tx *tx) createCollection(collection *Collection) (*Collection, error) {
	collection.tx = tx
	collectionBytes := collection.Serialize()

	rootCollection := tx.GetRootCollection()
	err := rootCollection.Put(collection.name, collectionBytes)
	if err != nil {
		return nil, err
	}

	return collection, nil
}
func (tx *tx) DeleteCollection(name []byte) error {
	if !tx.isWrite {
		return writeInsideReadTxErr
	}

	rootCollection := tx.GetRootCollection()

	return rootCollection.Remove(name)

}
