## DH Database

- Building my own Custom Database from scratch with Golang.
- All I know is that we are going to be using B-Trees

## Executive Summary

DH-DB is a persistent, transactional key-value database implemented in Go. It features a **B-Tree indexing structure**, **page-based storage**, **ACID-compliant transactions**, and a **hierarchical collection model**. The system is designed around a layered architecture that separates concerns between storage management, indexing, and transaction handling.

---

## 1. Architecture Overview

```mermaid
graph TB
    subgraph "Application Layer"
        APP[main.go]
    end
    
    subgraph "Database Layer"
        DB[DB]
        TX[Transaction tx]
    end
    
    subgraph "Data Access Layer"
        DAL[DataLayer]
        COLL[Collection]
        NODE[Node / B-Tree]
    end
    
    subgraph "Storage Layer"
        META[Meta]
        FL[Freelist]
        PAGE[Page Manager]
    end
    
    subgraph "Disk"
        FILE[(Database File)]
    end
    
    APP --> DB
    DB --> TX
    TX --> COLL
    TX --> NODE
    COLL --> NODE
    NODE --> DAL
    DAL --> META
    DAL --> FL
    DAL --> PAGE
    PAGE --> FILE
```

### Layer Responsibilities

| Layer | Components | Responsibility |
|-------|------------|----------------|
| **Database** | [DB](file:///Users/mac/Documents/Build%20DB/DH-DB), [tx](file:///Users/mac/Documents/Build%20DB/dal/tx.go#3-10) | Connection management, transaction lifecycle, concurrency control |
| **Data Access** | [DataLayer](file:///Users/mac/Documents/Build%20DB/dal/data-access-layer.go#31-41), [Collection](file:///Users/mac/Documents/Build%20DB/dal/collection.go#8-15), [Node](file:///Users/mac/Documents/Build%20DB/dal/node.go#15-23) | B-Tree operations, CRUD on collections, key-value storage |
| **Storage** | [Meta](file:///Users/mac/Documents/Build%20DB/dal/meta.go#14-18), [Freelist](file:///Users/mac/Documents/Build%20DB/dal/freeelist.go#12-16), [page](file:///Users/mac/Documents/Build%20DB/dal/data-access-layer.go#15-19) | Page allocation, metadata persistence, free space tracking |
| **Disk** | File I/O | Raw read/write operations |

---

## 2. File Format & Storage Model

### 2.1 Page-Based Storage

The database uses a **fixed-size page model** where all data is organized into pages. Page size defaults to the OS page size (typically 4KB or 16KB).

```
┌─────────────────────────────────────────────────────────────┐
│                     DATABASE FILE                            │
├────────────┬────────────┬────────────┬────────────┬─────────┤
│  Page 0    │  Page 1    │  Page 2    │  Page 3    │   ...   │
│  (Meta)    │ (Freelist) │  (Node)    │  (Node)    │         │
└────────────┴────────────┴────────────┴────────────┴─────────┘
```

### 2.2 Metadata Page (Page 0)

The first page contains critical database metadata:

| Offset | Size | Field | Description |
|--------|------|-------|-------------|
| 0 | 4 bytes | Magic Number | `0xD00DB00D` - File format identifier |
| 4 | 8 bytes | Root | Root B-Tree node page number |
| 12 | 8 bytes | Freelist Page | Page number of freelist |

```go
type Meta struct {
    Root         pgNum  // Root node of the master B-Tree
    freelistPage pgNum  // Location of freelist data
}
```

### 2.3 Freelist

The freelist tracks **page allocation** and **reclaimed pages** for reuse:

```go
type Freelist struct {
    MaxPage   pgNum    // Highest allocated page number
    FreePages []pgNum  // Stack of freed pages available for reuse
}
```

**Allocation Strategy:**
1. Check if `FreePages` has available pages (LIFO reuse)
2. If empty, increment `MaxPage` and allocate new page

---

## 3. B-Tree Index Structure

### 3.1 Node Design

Each B-Tree node is stored on a single page with a **slotted page layout**:

```
┌─────────────────────────────────────────────────────────────┐
│                      NODE PAGE                               │
├─────────────────────────────────────────────────────────────┤
│ HEADER (3 bytes)                                             │
│ ┌─────────┬──────────────┐                                  │
│ │ isLeaf  │ itemsCount   │                                  │
│ │ (1 byte)│ (2 bytes)    │                                  │
│ └─────────┴──────────────┘                                  │
├─────────────────────────────────────────────────────────────┤
│ CELL POINTERS (Left → Right)                                │
│ ┌────────────┬────────────┬────────────┐                    │
│ │ childPtr₀  │ offset₀    │ childPtr₁  │ ...                │
│ │ (8 bytes)  │ (2 bytes)  │ (8 bytes)  │                    │
│ └────────────┴────────────┴────────────┘                    │
├─────────────────────────────────────────────────────────────┤
│                    FREE SPACE                                │
├─────────────────────────────────────────────────────────────┤
│ KEY-VALUE DATA (Right → Left)                               │
│ ┌─────────────────────────────────────────┐                 │
│ │ klen | key | vlen | value | klen | ...  │                 │
│ └─────────────────────────────────────────┘                 │
└─────────────────────────────────────────────────────────────┘
```

### 3.2 Node Structure

```go
type Node struct {
    *DataLayer           // Embedded for storage operations
    tx         *tx       // Transaction context
    PageNum    pgNum     // This node's page number
    Items      []Item    // Key-value pairs
    childNodes []pgNum   // Child node pointers (empty for leaf nodes)
}

type Item struct {
    Key   []byte
    Value []byte
}
```

### 3.3 B-Tree Properties

| Property | Configuration |
|----------|---------------|
| **Fill Factor** | Configurable via `MinFillPercent` (default: 50%) and `MaxFillPercent` |
| **Split Threshold** | Node splits when size exceeds `pageSize × maxFillPercent` |
| **Merge Threshold** | Node merges when size falls below `pageSize × minFillPercent` |
| **Leaf Detection** | `len(childNodes) == 0` indicates a leaf node |

### 3.4 B-Tree Operations

#### Search Algorithm

```mermaid
flowchart TD
    A[Start at Root] --> B{Key in current node?}
    B -->|Yes| C[Return item]
    B -->|No| D{Is leaf node?}
    D -->|Yes| E[Key not found]
    D -->|No| F[Find child pointer]
    F --> G[Load child node]
    G --> B
```

#### Insertion with Split

```mermaid
flowchart TD
    A[Insert item into leaf] --> B{Node overpopulated?}
    B -->|No| C[Done]
    B -->|Yes| D[Find split index]
    D --> E[Create new sibling node]
    E --> F[Move middle item to parent]
    F --> G[Update parent's child pointers]
    G --> H{Parent overpopulated?}
    H -->|Yes| D
    H -->|No| C
```

#### Deletion with Rebalancing

The system supports three rebalancing strategies:
1. **Rotate Right** - Borrow from left sibling via parent
2. **Rotate Left** - Borrow from right sibling via parent  
3. **Merge** - Combine with sibling when neither can spare elements

---

## 4. Transaction System

### 4.1 Transaction Model

DH-DB implements a **reader-writer lock** based transaction system:

```go
type tx struct {
    dirtyNodes     map[pgNum]*Node  // Modified nodes pending commit
    pagesToDelete  []pgNum          // Pages to free on commit
    allocatedPages []pgNum          // New pages (freed on rollback)
    db             *DB              // Database reference
    isWrite        bool             // Read-only vs read-write
}
```

### 4.2 Concurrency Control

```mermaid
sequenceDiagram
    participant W as Write TX
    participant L as RWLock
    participant R as Read TX
    
    W->>L: Lock()
    Note over W,L: Exclusive access
    W->>W: Modify nodes
    W->>L: Unlock() [on Commit]
    
    R->>L: RLock()
    R->>L: RLock()
    Note over R,L: Multiple readers allowed
    R->>L: RUnlock()
```

### 4.3 Transaction Lifecycle

| Operation | Behavior |
|-----------|----------|
| **WriteTX()** | Acquires exclusive write lock |
| **ReadTX()** | Acquires shared read lock |
| **Commit()** | Writes dirty nodes, frees deleted pages, writes freelist, releases lock |
| **Rollback()** | Discards dirty nodes, frees allocated pages, releases lock |

---

## 5. Collection Model

### 5.1 Hierarchical Structure

Collections are stored in a **master B-Tree** (root collection) where each collection's metadata is a key-value entry:

```
┌─────────────────────────────────────────────────────────────┐
│                    ROOT B-TREE                               │
│  ┌───────────────────┬────────────────────────────────┐     │
│  │ "collection1"     │ Serialized Collection Metadata │     │
│  ├───────────────────┼────────────────────────────────┤     │
│  │ "users"           │ Serialized Collection Metadata │     │
│  ├───────────────────┼────────────────────────────────┤     │
│  │ "orders"          │ Serialized Collection Metadata │     │
│  └───────────────────┴────────────────────────────────┘     │
└─────────────────────────────────────────────────────────────┘
         │                    │                    │
         ▼                    ▼                    ▼
    ┌─────────┐         ┌─────────┐         ┌─────────┐
    │ B-Tree  │         │ B-Tree  │         │ B-Tree  │
    │(coll 1) │         │(users)  │         │(orders) │
    └─────────┘         └─────────┘         └─────────┘
```

### 5.2 Collection Serialization

```
┌──────────────┬─────────────────┬────────────┐
│ name_length  │ name            │ root       │
│ (2 bytes)    │ (variable)      │ (8 bytes)  │
└──────────────┴─────────────────┴────────────┘
```

### 5.3 Collection API

```go
// Create or get a collection
c, _ := tx.GetCollection([]byte("users"))
if c == nil {
    c, _ = tx.CreateCollection([]byte("users"))
}

// CRUD operations
c.Put([]byte("key"), []byte("value"))
item, _ := c.Find([]byte("key"))
c.Remove([]byte("key"))
```

---

## 6. Component Interaction Diagram

```mermaid
sequenceDiagram
    participant App
    participant DB
    participant TX
    participant Collection
    participant Node
    participant DAL
    participant Disk

    App->>DB: Open("database.db")
    DB->>DAL: NewDataLayer()
    DAL->>Disk: Read Meta Page
    DAL->>Disk: Read Freelist
    
    App->>DB: WriteTX()
    DB->>TX: newTx(db, true)
    DB-->>App: tx
    
    App->>TX: CreateCollection("users")
    TX->>DAL: WriteNode(emptyNode)
    DAL->>Disk: Write page
    TX->>Collection: Put(name, metadata)
    
    App->>Collection: Put("key1", "value1")
    Collection->>TX: GetNode(root)
    TX->>DAL: GetNode()
    DAL->>Disk: Read page
    Collection->>Node: FindKey()
    Collection->>Node: addItem()
    Collection->>TX: WriteNode()
    
    App->>TX: Commit()
    TX->>DAL: WriteNode() [for each dirty node]
    TX->>DAL: WriteFreelist()
    TX->>DB: Unlock()
```

---

## 7. File Structure

```
DH-DB/
├── main.go                    # Entry point & usage examples
├── go.mod                     # Go module definition
└── dal/                       # Data Access Layer package
    ├── const.go               # Constants (page sizes, magic number)
    ├── data-access-layer.go   # Core DAL: page I/O, node operations
    ├── db.go                  # Database wrapper with locking
    ├── tx.go                  # Transaction implementation
    ├── collection.go          # Collection CRUD operations
    ├── node.go                # B-Tree node & algorithms
    ├── meta.go                # Metadata serialization
    └── freeelist.go           # Free page management
```

| File | Lines | Purpose |
|------|-------|---------|
| [data-access-layer.go](file:///Users/mac/Documents/Build%20DB/dal/data-access-layer.go) | 269 | Page I/O, node read/write, thresholds |
| [node.go](file:///Users/mac/Documents/Build%20DB/dal/node.go) | 436 | B-Tree structure, search, insert, delete, rebalance |
| [collection.go](file:///Users/mac/Documents/Build%20DB/dal/collection.go) | 229 | Collection API, Find/Put/Remove |
| [tx.go](file:///Users/mac/Documents/Build%20DB/dal/tx.go) | 151 | Transaction lifecycle, commit/rollback |
| [freeelist.go](file:///Users/mac/Documents/Build%20DB/dal/freeelist.go) | 69 | Page allocation & recycling |
| [meta.go](file:///Users/mac/Documents/Build%20DB/dal/meta.go) | 54 | Database metadata persistence |
| [db.go](file:///Users/mac/Documents/Build%20DB/dal/db.go) | 41 | DB handle, RWLock, TX factory |
| [const.go](file:///Users/mac/Documents/Build%20DB/dal/const.go) | 15 | Size constants, error definitions |

---

## 8. Design Decisions & Trade-offs

### 8.1 Strengths

| Aspect | Design Choice | Benefit |
|--------|---------------|---------|
| **Simplicity** | Single-file storage | Easy deployment, no external dependencies |
| **Durability** | Page-based writes | Atomic page updates reduce corruption risk |
| **Flexibility** | Variable key/value sizes | No artificial limits on data size |
| **Efficiency** | Slotted page layout | Compact storage with O(1) offset lookup |
| **Extensibility** | Collection abstraction | Multiple namespaced key-value stores |

### 8.2 Known Limitations

| Limitation | Impact | Potential Enhancement |
|------------|--------|----------------------|
| Single writer | Write throughput limited | MVCC or finer-grained locking |
| No WAL | Crash recovery limited | Write-ahead logging |
| In-memory freelist | Large freelist = memory pressure | On-disk freelist pages |
| No compression | Larger file size | Page-level compression |
| No checksums | Silent corruption possible | CRC32 per page |

---

## 9. Usage Example

```go
package main

import (
    "fmt"
    dal "DH-DB/dal"
)

func main() {
    // Open database
    db, _ := dal.Open("./mydb", &dal.Options{
        PageSize:       4096,
        MinFillPercent: 0.125,
        MaxFillPercent: 0.25,
    })
    defer db.Close()

    // Write transaction
    tx := db.WriteTX()
    
    // Get or create collection
    c, _ := tx.GetCollection([]byte("users"))
    if c == nil {
        c, _ = tx.CreateCollection([]byte("users"))
    }

    // Insert data
    c.Put([]byte("user:1"), []byte(`{"name":"Alice"}`))
    c.Put([]byte("user:2"), []byte(`{"name":"Bob"}`))

    // Query data
    item, _ := c.Find([]byte("user:1"))
    fmt.Printf("Found: %s\n", item.Value)

    // Commit transaction
    tx.Commit()
}
```

---

## 10. Conclusion

DH-DB demonstrates a well-structured implementation of a persistent key-value store with:

- ✅ **B-Tree indexing** for efficient key lookups and range operations
- ✅ **Page-based storage** with slotted page layout
- ✅ **ACID transactions** with reader-writer lock concurrency
- ✅ **Hierarchical collections** for data organization
- ✅ **Space reclamation** via freelist management

The architecture follows clean separation of concerns and provides a solid foundation for further enhancements such as write-ahead logging, MVCC, and distributed replication.
