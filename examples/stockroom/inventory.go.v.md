# stockroom/inventory

Track stock on hand, reservations, and shipments in a bin with a fixed capacity.

## Permissions
- Only: `pure`

## Invariants
- `Inventory`: `0 <= Reserved <= OnHand <= Capacity`

## Behavior

### `Inventory::Receive(bin: mut Inventory, quantity: i64) -> bool`

Receive a positive quantity when it fits in the bin. Keep existing reservations.

- Returns `result == (0 < quantity <= old(bin.Capacity) - old(bin.OnHand))`
- Returns `bin.Capacity == old(bin.Capacity) and bin.Reserved == old(bin.Reserved)`
- Returns `bin.OnHand == (if result then old(bin.OnHand) + quantity else old(bin.OnHand))`

| bin | quantity | returns |
| --- | --- | --- |
| Inventory { Capacity: 10, OnHand: 7, Reserved: 2 } | 3 | true |
| Inventory { Capacity: 10, OnHand: 7, Reserved: 2 } | 4 | false |
| Inventory { Capacity: 10, OnHand: 10, Reserved: 0 } | 1 | false |
| Inventory { Capacity: 0, OnHand: 0, Reserved: 0 } | 0 | false |

### `Inventory::Reserve(bin: mut Inventory, quantity: i64) -> bool`

Reserve stock that is on hand and available to promise.

- Returns `result == (0 < quantity <= old(bin.OnHand) - old(bin.Reserved))`
- Returns `bin.Capacity == old(bin.Capacity) and bin.OnHand == old(bin.OnHand)`
- Returns `bin.Reserved == (if result then old(bin.Reserved) + quantity else old(bin.Reserved))`

| bin | quantity | returns |
| --- | --- | --- |
| Inventory { Capacity: 10, OnHand: 8, Reserved: 3 } | 5 | true |
| Inventory { Capacity: 10, OnHand: 8, Reserved: 3 } | 6 | false |
| Inventory { Capacity: 10, OnHand: 8, Reserved: 3 } | -1 | false |

### `Inventory::Release(bin: mut Inventory, quantity: i64) -> bool`

Cancel some or all of an existing reservation and make those units available again.

- Returns `result == (0 < quantity <= old(bin.Reserved))`
- Returns `bin.Capacity == old(bin.Capacity) and bin.OnHand == old(bin.OnHand)`
- Returns `bin.Reserved == (if result then old(bin.Reserved) - quantity else old(bin.Reserved))`

| bin | quantity | returns |
| --- | --- | --- |
| Inventory { Capacity: 10, OnHand: 8, Reserved: 3 } | 3 | true |
| Inventory { Capacity: 10, OnHand: 8, Reserved: 3 } | 4 | false |
| Inventory { Capacity: 10, OnHand: 8, Reserved: 0 } | 0 | false |

### `Inventory::Ship(bin: mut Inventory, quantity: i64) -> bool`

Ship reserved units and deduct them from stock on hand.

- Returns `result == (0 < quantity <= old(bin.Reserved))`
- Returns `bin.Capacity == old(bin.Capacity)`
- Returns `bin.OnHand == (if result then old(bin.OnHand) - quantity else old(bin.OnHand))`
- Returns `bin.Reserved == (if result then old(bin.Reserved) - quantity else old(bin.Reserved))`

| bin | quantity | returns |
| --- | --- | --- |
| Inventory { Capacity: 10, OnHand: 8, Reserved: 3 } | 3 | true |
| Inventory { Capacity: 10, OnHand: 8, Reserved: 3 } | 4 | false |
| Inventory { Capacity: 10, OnHand: 8, Reserved: 0 } | 1 | false |
