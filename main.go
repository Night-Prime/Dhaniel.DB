package main

import (
	dal "DH-DB/dal"
	"fmt"
	"os"
)

func main() {
	options := &dal.Options{
		PageSize:       os.Getpagesize(),
		MinFillPercent: 0.125,
		MaxFillPercent: 0.25,
	}

	db, err := dal.Open("./mainTest", options)
	if err != nil {
		fmt.Printf("Failed to open database: %v\n", err)
		return
	}

	defer db.Close()

	tx := db.WriteTX()

	c, err := tx.GetCollection([]byte("collection1"))
	if err != nil {
		tx.Rollback()
		fmt.Printf("Failed to get collection: %v\n", err)
		return
	}

	if c == nil {
		c, err = tx.CreateCollection([]byte("collection1"))
		if err != nil {
			tx.Rollback()
			fmt.Printf("Failed to create collection: %v\n", err)
			return
		}
	}

	err = c.Put([]byte("Key1"), []byte("Value1"))
	if err != nil {
		tx.Rollback()
		fmt.Printf("Failed to put: %v\n", err)
		return
	}
	err = c.Put([]byte("Key2"), []byte("Value2"))
	if err != nil {
		tx.Rollback()
		fmt.Printf("Failed to put: %v\n", err)
		return
	}

	item, _ := c.Find([]byte("Key2"))
	fmt.Printf("key is: %s, value is: %s\n", item.Key, item.Value)

	err = c.Remove([]byte("Key1"))
	if err != nil {
		tx.Rollback()
		fmt.Printf("Failed to remove: %v\n", err)
		return
	}

	item, err = c.Find([]byte("Key1"))
	if err != nil {
		fmt.Printf("Failed to find: %v\n", err)
		return
	}

	fmt.Printf("item for Key1 is: %+v\n", item)

	err = tx.Commit()
	if err != nil {
		fmt.Printf("Failed to commit: %v\n", err)
	}
}
