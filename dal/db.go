package dal

import (
	"os"
	"sync"
)

type DB struct {
	rwLock sync.RWMutex
	*DataLayer
}

func Open(path string, options *Options) (*DB, error) {
	var err error

	options.PageSize = os.Getpagesize()
	dal, err := NewDataLayer(path, options)
	if err != nil {
		return nil, err
	}

	return &DB{
		rwLock:    sync.RWMutex{},
		DataLayer: dal,
	}, nil
}

func (db *DB) Close() error {
	return db.DataLayer.Close()
}

func (db *DB) ReadTX() *tx {
	db.rwLock.RLock()
	return newTx(db, false)
}

func (db *DB) WriteTX() *tx {
	db.rwLock.Lock()
	return newTx(db, true)
}
